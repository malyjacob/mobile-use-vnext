package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestAppTransitionEvidence(t *testing.T) {
	for _, scenario := range []string{"old", "hidden", "residual", "persistent", "empty", "unreadable", "last", "sparse"} {
		runWithVirtualTime(t, scenario, func(t *testing.T) {
			h := newHarness(t)
			first := h.startSession()
			old := device.Task{TaskID: 42, RootID: 42, Package: "com.example", DisplayID: 12}
			next := device.Task{TaskID: 77, RootID: 77, Package: "com.next", DisplayID: 12}
			h.addTask(old)
			h.ownTask(old, TaskOwned, nil)
			h.addTask(next)
			h.ownTask(next, TaskOwned, nil)
			fg := device.Foreground{State: device.ForegroundPresent, Package: next.Package, TaskID: intPtr(77)}
			frame := func(pkg string, visible bool) captureStep {
				return func(f *fakeDevice, d device.Display) (device.Capture, error) {
					c, err := f.captureLocked(d)
					c.Foreground = fg
					c.Nodes[1].Text = pkg
					for i := range c.Nodes {
						c.Nodes[i].Package = pkg
						c.Nodes[i].Visible = visible
					}
					return c, err
				}
			}
			good := frame(next.Package, true)
			initial := good
			req := &protocol.AppRequest{Kind: protocol.AppKindClose, Reference: first.Observation.ID, Target: &protocol.AppTarget{UseTask: true, TaskID: 42}}
			if scenario == "old" || scenario == "persistent" || scenario == "sparse" {
				initial = frame(old.Package, true)
				req = appOpenRequest(first.Observation, next.Package)
			}
			if scenario == "sparse" {
				initial = frame(old.Package, false)
			}
			if scenario == "hidden" || scenario == "empty" || scenario == "unreadable" || scenario == "last" {
				initial = frame(next.Package, false)
			}
			h.device.mu.Lock()
			h.device.recentKnown = true
			h.device.recentIDs = map[int]bool{42: true, 77: true}
			h.device.foregroundHook = func() { h.device.mu.Lock(); defer h.device.mu.Unlock(); h.device.foreground = &fg }
			h.device.captureSteps = []captureStep{initial, initial, good, good}
			switch scenario {
			case "persistent", "empty", "sparse":
				h.device.captureSteps = []captureStep{initial}
			case "unreadable":
				h.device.captureSteps = []captureStep{initial, failingCapture()}
			case "last":
				h.device.captureSteps = []captureStep{initial, initial, initial, initial, good}
			}
			before := h.device.captureCalls
			h.device.mu.Unlock()
			r, e := h.engine.App(context.Background(), "agent", "Ptransition", req)
			if e != nil || r.Outcome != OutcomeExecuted || r.Observation == nil {
				t.Fatalf("setup: %+v %v", r, e)
			}
			o := r.Observation
			switch scenario {
			case "persistent":
				if o.ID != "" || o.Status != "failed" || o.Error == nil || o.Error.Code != protocol.CodeHierarchyFailed {
					t.Fatalf("published conflicting frame: %+v", o)
				}
				return
			case "empty", "unreadable", "last", "sparse":
				q := o.Quality
				if q == nil || o.ID == "" {
					t.Fatalf("missing observation: %+v", o)
				}
				if scenario == "unreadable" {
					if q.State != "unknown" || q.Samples != 1 || q.StopReason != "unreadable" {
						t.Fatalf("quality=%+v", q)
					}
				} else if q.State != "unstable" || q.Samples < 2 || (scenario == "last" && len(o.Tree.Full.Root.Children) == 0) {
					t.Fatalf("quality=%+v", q)
				}
				return
			}
			if scenario == "residual" {
				if !*r.App.Complete || !*r.App.Tasks[0].RecentsCleaned {
					t.Fatal("close incomplete")
				}
				h.addTask(old) // TaskList still names the closed task, not in recents or foreground.
				h.device.mu.Lock()
				h.device.foreground = &fg
				h.device.mu.Unlock()
				reopened, err := h.engine.App(context.Background(), "agent", "Preopen", appOpenRequest(r.Observation, old.Package))
				h.engine.mu.Lock()
				ready := h.engine.current != nil && h.engine.current.ID == o.ID && h.engine.current.Status == ObservationReady
				h.engine.mu.Unlock()
				if !ready || reopened.Outcome != OutcomeNotExecuted {
					t.Fatal("refusal consumed O")
				}
				h.device.mu.Lock()
				defer h.device.mu.Unlock()
				if len(h.device.focusCalls) > 0 || h.device.launchCalls > 0 || err != nil || reopened.Error == nil || reopened.Error.Code != "task_lifecycle_busy" {
					t.Fatalf("focus=%v launches=%d outcome=%s error=%+v", h.device.focusCalls, h.device.launchCalls, reopened.Outcome, reopened.Error)
				}
				return
			}
			h.device.mu.Lock()
			defer h.device.mu.Unlock()
			count := h.device.captureCalls - before
			tree, _ := json.Marshal(r.Observation.Tree.Full)
			if !bytes.Contains(tree, []byte(next.Package)) || count != 4 || o.Quality.State != "stable" || len(r.Observation.Tree.Full.Root.Children) == 0 {
				t.Fatalf("captures=%d children=%d quality=%+v", count, len(r.Observation.Tree.Full.Root.Children), r.Observation.Quality)
			}
		})
	}
}

func TestAppTransitionClosureLimits(t *testing.T) {
	s := sessionState{Mode: "virtual", Display: device.Display{ID: 12, Generation: "a"}}
	now := time.Now()
	task := device.Task{Package: "a", DisplayID: 12, RootID: 1, HasUserID: true}
	for i := 1; i <= 17; i++ {
		task.TaskID = i
		s.rememberClosure(task, now)
	}
	s.rememberClosure(task, now)
	m := s.closuresFor("a", now)
	if len(m) != 16 || m[1].task.TaskID != 0 || len(s.closuresFor("a", now.Add(10*time.Second))) != 0 {
		t.Fatal("closure bounds")
	}
	fg := device.Foreground{State: device.ForegroundPresent, Package: "a", TaskID: intPtr(17)}
	if b, u := m.restricted(task, fg, now); b || u {
		t.Fatal("exact foreground refused")
	}
	task.UserID++
	if b, _ := m.restricted(task, device.Foreground{}, now); b {
		t.Fatal("cross-user restriction")
	}
	task.UserID--
	task.RootID++
	if b, _ := m.restricted(task, device.Foreground{}, now); b {
		t.Fatal("different root restricted")
	}
	s.Display.Generation = "b"
	if len(s.closuresFor("a", now)) != 0 {
		t.Fatal("cross-generation restriction")
	}
}

func TestAppTransitionReread(t *testing.T) {
	for _, scenario := range []string{"incomplete", "unknown", "alternative", "gone", "stop"} {
		t.Run(scenario, func(t *testing.T) {
			h := newHarness(t)
			first := h.startSession()
			task := device.Task{Package: "com.next", TaskID: 77, RootID: 77, HasUserID: true, DisplayID: 12}
			alt := task
			alt.TaskID = 88
			alt.RootID = 88
			h.engine.mu.Lock()
			h.engine.session.rememberClosure(task, time.Now())
			h.engine.mu.Unlock()
			h.ownTask(alt, TaskBorrowed, intPtr(0))
			last := taskSnapshotStep{complete: true, tasks: []device.Task{task, alt}}
			switch scenario {
			case "incomplete":
				last.complete = false
			case "unknown":
				last.tasks[0].Package = ""
			case "gone":
				last.tasks = nil
			}
			h.device.mu.Lock()
			h.device.taskSnapshotScript = []taskSnapshotStep{{complete: true, tasks: []device.Task{task}}, last}
			h.device.launchTask = &alt
			calls := 0
			h.device.foregroundHook = func() {
				calls++
				if calls == 2 && scenario == "stop" {
					stopNow(t, h)
				}
				if calls == 2 && scenario == "alternative" {
					h.device.mu.Lock()
					h.device.foreground = &device.Foreground{State: device.ForegroundPresent, Package: alt.Package, TaskID: intPtr(88)}
					h.device.mu.Unlock()
				}
			}
			h.device.mu.Unlock()
			req := appOpenRequest(first.Observation, task.Package)
			r, err := h.engine.App(context.Background(), "agent", "Preread", req)
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "stop" {
				_, err = h.engine.App(context.Background(), "agent", "Preread", req)
				if err != nil {
					t.Fatal(err)
				}
			}
			h.device.mu.Lock()
			defer h.device.mu.Unlock()
			if scenario != "stop" && h.device.taskSnapshotCalls != 2 {
				t.Fatalf("snapshot count=%d", h.device.taskSnapshotCalls)
			}
			switch scenario {
			case "alternative":
				if len(h.device.focusCalls) != 1 || h.device.focusCalls[0] != 88 || r.App.Ownership != TaskBorrowed {
					t.Fatalf("focus=%v view=%+v", h.device.focusCalls, r.App)
				}
			case "gone":
				if h.device.launchCalls != 1 || len(h.device.focusCalls) != 0 {
					t.Fatal("did not use fresh baseline")
				}
			default:
				if len(h.device.focusCalls) != 0 || h.device.launchCalls != 0 || r.Error == nil {
					t.Fatalf("unexpected dispatch: %+v", r)
				}
				if scenario == "unknown" && r.Error.Code != protocol.CodeTaskLifecycleBusy || scenario == "incomplete" && r.Error.Code != protocol.CodeDeviceUnavailable {
					t.Fatalf("error=%+v", r.Error)
				}
			}
		})
	}
}

func TestAppTransitionSource(t *testing.T) {
	a := appTransition{pkg: "a", task: 1, display: 12, generation: "g"}
	c := device.Capture{Display: device.Display{ID: 12, Generation: "g"}, Foreground: device.Foreground{State: device.ForegroundPresent, Package: "b", TaskID: intPtr(2)}, Nodes: []device.RawNode{{Visible: true, Package: "a"}, {Visible: true, Package: "a"}}}
	p := &Projection{Tree: &protocol.Tree{Root: &protocol.Node{Children: []*protocol.Node{{Ref: "x"}, {Ref: "y"}}}}, Source: map[string]int{"x": 0, "y": 1}}
	if a.classify(&c, p) != transitionOld {
		t.Fatal("missed old package")
	}
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{Type: 1, Package: "a"}, {Type: 2}}
	if a.classify(&c, p) != transitionClear {
		t.Fatal("overlay")
	}
	c.Windows = c.Windows[:1]
	c.Nodes[1].Package = "b"
	if a.classify(&c, p) != transitionClear {
		t.Fatal("mixed")
	}
	p.Tree.Root.Children = nil
	c.Foreground.State = device.ForegroundNone
	if a.classify(&c, p) != transitionClear {
		t.Fatal("empty display")
	}
	c.Foreground.State = device.ForegroundPresent
	c.Foreground.Package = "a"
	if a.classify(&c, p) != transitionClear {
		t.Fatal("same package")
	}
}

func TestAppTransitionStopDuringContinuation(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	old := device.Task{TaskID: 42, RootID: 42, DisplayID: 12, Package: "com.example"}
	h.addTask(old)
	entered := make(chan struct{})
	calls := 0
	h.engine.dev = &hookedDevice{Device: h.device, capture: func(ctx context.Context, d device.Display) (device.Capture, error) {
		calls++
		if calls == 3 {
			close(entered)
			<-ctx.Done()
			return device.Capture{}, ctx.Err()
		}
		c, err := h.device.Capture(ctx, d)
		c.Foreground = device.Foreground{State: device.ForegroundPresent, Package: "com.next", TaskID: intPtr(77)}
		return c, err
	}}
	done := make(chan callResult, 1)
	go func() {
		r, e := h.engine.App(context.Background(), "agent", "PstopClose", &protocol.AppRequest{Kind: protocol.AppKindClose, Reference: first.Observation.ID, Target: &protocol.AppTarget{UseTask: true, TaskID: 42}})
		done <- callResult{r, e}
	}()
	awaitSignal(t, entered)
	stopNow(t, h)
	r := awaitCall(t, done)
	if r.Outcome != OutcomeExecuted || r.Observation != nil && r.Observation.ID != "" {
		t.Fatalf("late close result=%+v", r)
	}
}
