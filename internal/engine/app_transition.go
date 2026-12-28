package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type transitionRisk uint8

const (
	transitionClear transitionRisk = iota
	transitionEmpty
	transitionOld
)

type appTransition struct {
	pkg, generation string
	task, display   int
}

// transitionFrom snapshots only the claimed observation's context under mu.
func transitionFrom(s *sessionState, o *observationState) appTransition {
	if s == nil || s.Mode != "virtual" || o == nil || o.Foreground.State != device.ForegroundPresent || o.Foreground.TaskID == nil {
		return appTransition{}
	}
	return appTransition{o.Foreground.Package, o.DisplayGeneration, *o.Foreground.TaskID, o.DisplayID}
}

func stablePair(a, b *sampleFrame) bool {
	return a.transition == transitionClear && b.transition == transitionClear && a.digest == b.digest
}

// classify uses the uncommitted preview. A mixed or ambiguous source cannot
// establish that a page belongs entirely to the departed app.
func (a appTransition) classify(c *device.Capture, p *Projection) transitionRisk {
	fg := c.Foreground
	if a.pkg == "" || a.task <= 0 || a.display != c.Display.ID || a.generation != c.Display.Generation ||
		fg.State != device.ForegroundPresent || fg.Package == "" || fg.Package == a.pkg || fg.TaskID == nil || *fg.TaskID <= 0 || *fg.TaskID == a.task {
		return transitionClear
	}
	root := p.Tree.Root
	if len(root.Children) == 0 {
		return transitionEmpty
	}
	if c.WindowListOverflow || c.WindowListMalformed {
		return transitionClear
	}
	if c.WindowListKnown {
		if len(c.Windows) != 1 {
			return transitionClear
		}
		w := c.Windows[0]
		if w.Type != 1 || w.Package != "" && w.Package != a.pkg {
			return transitionClear
		}
	}
	seen := false
	stack := []*protocol.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		stack = append(stack, n.Children...)
		if n == root || n.Context {
			continue
		}
		i, ok := p.Source[n.Ref]
		if !ok || i < 0 || i >= len(c.Nodes) || !c.Nodes[i].Visible || c.Nodes[i].Package != a.pkg {
			return transitionClear
		}
		seen = true
	}
	if seen {
		return transitionOld
	}
	return transitionClear
}

const closureWindow = 10 * time.Second
const closureLimit = 16

type recentClosure struct {
	task       device.Task
	generation string
	at         time.Time
}

// A closure is a temporary reason to question reuse, never authority to
// launch, remove or kill. Entries belong only to this session.
func (s *sessionState) rememberClosure(t device.Task, at time.Time) {
	kept := s.recentClosures[:0]
	for _, m := range s.recentClosures {
		if m.task.TaskID != t.TaskID {
			kept = append(kept, m)
		}
	}
	if len(kept) == closureLimit {
		kept = kept[:copy(kept, kept[1:])]
	}
	s.recentClosures = append(kept, recentClosure{t, s.Display.Generation, at})
}

type closureSet map[int]recentClosure

func (s *sessionState) closuresFor(pkg string, now time.Time) closureSet {
	var marks closureSet
	for _, m := range s.recentClosures {
		if s.Mode == "virtual" && m.task.Package == pkg && m.task.DisplayID == s.Display.ID && m.generation == s.Display.Generation && now.Before(m.at.Add(closureWindow)) {
			if marks == nil {
				marks = make(closureSet)
			}
			marks[m.task.TaskID] = m
		}
	}
	return marks
}

func (marks closureSet) restricted(t device.Task, fg device.Foreground, now time.Time) (blocked, unknown bool) {
	m, ok := marks[t.TaskID]
	if !ok || !now.Before(m.at.Add(closureWindow)) {
		return false, false
	}
	if t.Package == "" || !t.HasUserID || t.RootID <= 0 {
		return false, true
	}
	exact := fg.State == device.ForegroundPresent && fg.Package == t.Package && fg.TaskID != nil && *fg.TaskID == t.TaskID
	return !exact && m.task.DisplayID == t.DisplayID && m.task.Package == t.Package && m.task.UserID == t.UserID && m.task.RootID == t.RootID, false
}

// openBaseline discards the first snapshot entirely when a recent closure
// needs confirmation. Only the final read may change ownership records.
func (e *Engine) openBaseline(work *workState, s *sessionState, pkg string) ([]device.Task, *device.Task, *protocol.APIError) {
	e.mu.Lock()
	display := s.Display
	marks := s.closuresFor(pkg, time.Now())
	e.mu.Unlock()
	stopped := protocol.NewError(409, protocol.CodeStopped, "应用启动已撤销")
	busy := protocol.NewError(409, protocol.CodeTaskLifecycleBusy, "近期关闭的任务状态尚未确认，请核验后重试")
	for attempt := 0; ; attempt++ {
		var all []device.Task
		var err error
		complete := true
		if len(marks) == 0 {
			all, err = e.dev.TaskList(work.Ctx)
		} else {
			var snap device.TaskSnapshot
			snap, err = e.dev.TaskSnapshot(work.Ctx)
			all, complete = snap.Tasks, snap.Complete
		}
		if e.workRevoked(work) {
			return nil, nil, stopped
		}
		if err != nil || !complete {
			return nil, nil, protocol.NewError(503, protocol.CodeDeviceUnavailable, "无法读取完整任务清单")
		}
		fg, _ := e.dev.Foreground(work.Ctx, display.ID)
		if e.workRevoked(work) {
			return nil, nil, stopped
		}
		reuse := selectReusableTask(all, pkg, display.ID, fg)
		named := all
		if len(marks) > 0 {
			now := time.Now()
			named = make([]device.Task, 0, len(all))
			eligible := make([]device.Task, 0, len(all))
			unknown, blocked := false, false
			for _, t := range all {
				restricted, unclear := marks.restricted(t, fg, now)
				unknown = unknown || unclear
				if t.Package != "" {
					named = append(named, t)
				}
				if !restricted {
					eligible = append(eligible, t)
				} else if reuse != nil && reuse.TaskID == t.TaskID {
					blocked = true
				}
			}
			if attempt == 0 && (unknown || blocked) {
				continue
			}
			if unknown {
				return nil, nil, busy
			}
			if blocked {
				reuse = selectReusableTask(eligible, pkg, display.ID, fg)
				if reuse == nil {
					return nil, nil, busy
				}
			}
		}
		e.mu.Lock()
		if e.session != s || s.Display != display || !e.workAuthorizedLocked(work, time.Now()) {
			e.mu.Unlock()
			return nil, nil, stopped
		}
		reconciled := e.reconcileEscapedTasksLocked(s, display, all)
		e.mu.Unlock()
		if reconciled > 0 {
			e.logReconciled("app.open", display.ID, reconciled)
			e.persistAsync()
		}
		return named, reuse, nil
	}
}
