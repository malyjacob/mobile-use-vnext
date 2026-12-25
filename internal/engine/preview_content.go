package engine

import (
	"context"
	"math"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	previewInterval      = 2 * time.Second
	previewVisibilityTTL = time.Second
	previewReadBudget    = 150 * time.Millisecond
	previewConfirmDelay  = 120 * time.Millisecond
	previewRoundBudget   = 2*previewReadBudget + previewConfirmDelay
	previewEmpty         = "empty"
)

// PreviewBootMS is a local monotonic clock read (zero if unavailable).
// PreviewForeground is the only I/O, always outside the state lock.
type previewDevice interface {
	PreviewBootMS() int64
	PreviewForeground(context.Context, int) (string, error)
}

// One in-memory projection per virtual session. Hiding the preview revokes
// the outstanding read, but preserves both the frame boundary and rate limit.
type previewState struct {
	content        protocol.PreviewContent
	visibleSinceMS int64
	reportedAt     time.Time
	frameMS        int64
	recheck        bool
	next           time.Time
	timer          *time.Timer
}

// Keep the physical slot until the adapter actually returns. Revoking a
// probe never waits for it and the slot cannot exclude ordinary work.
type previewProbe struct {
	ctx        context.Context
	cancel     context.CancelFunc
	revoked    bool
	deadline   time.Time
	session    *sessionState
	display    device.Display
	generation device.TransportGeneration
	seq        int64
}

type previewFact struct {
	state      string
	start, end int64
}

// Extract from the selected raw acquisition, never a compact/public tree.
func previewObservation(c *device.Capture) previewFact {
	f := previewFact{state: device.ForegroundUnknown, start: c.PreviewStartMS, end: c.PreviewEndMS}
	switch c.Foreground.State {
	case device.ForegroundPresent:
		f.state = device.ForegroundPresent
	case device.ForegroundNone:
		if c.PreviewSyntheticRoot && len(c.Nodes) == 1 && c.Root == 0 && c.WindowListKnown && len(c.Windows) == 0 &&
			!c.WindowListOverflow && !c.WindowListMalformed && !c.DisplayEvidence.Conflict {
			f.state = previewEmpty
		}
	}
	return f
}

func (e *Engine) initPreviewLocked() {
	if e.preview.content.Seq == 0 {
		d := e.session.Display
		e.preview.content = protocol.PreviewContent{DisplayID: d.ID, DisplayGeneration: d.Generation, Seq: 1, State: device.ForegroundUnknown}
	}
}

// Called only at the publication point of the selected observation. A
// reused final frame retains its acquisition interval, even after a wait.
func (e *Engine) commitPreviewObservationLocked(f previewFact) {
	dev, ok := e.dev.(previewDevice)
	if !ok || e.session.Mode != "virtual" || e.session.Display.ID <= 0 {
		return
	}
	e.preemptPreviewLocked()
	e.initPreviewLocked()
	boot := dev.PreviewBootMS()
	e.publishPreviewLocked(f, boot)
	if e.preview.content.State != device.ForegroundUnknown {
		due := time.Now().Add(previewInterval - time.Duration(boot-f.start)*time.Millisecond)
		if due.After(e.preview.next) {
			e.preview.next = due
		}
	}
}

func (e *Engine) publishPreviewLocked(f previewFact, boot int64) {
	p := &e.preview
	c := &p.content
	if f.start <= 0 || f.end < f.start || f.end > boot {
		f.state, f.start = device.ForegroundUnknown, 0
	} else if boot-f.start >= previewInterval.Milliseconds() || f.start < c.EmptyAtMS {
		f.state = device.ForegroundUnknown
	}
	c.Seq++
	c.State, c.SampledAtMS = f.state, f.start
	if f.state == previewEmpty {
		c.EmptyAtMS = f.end
		p.recheck = f.start < p.visibleSinceMS
		e.session.hudEvents = nil
	}
}

func (e *Engine) previewSessionLocked(now time.Time) bool {
	if e.shuttingDown || !e.hudSessionLiveLocked(now) || e.session.DisplayLost ||
		e.app.Display == nil || e.app.StopPending != nil || e.stopPendingLocked() ||
		e.app.Power == nil || e.app.Keyguard == nil || !e.app.ContractMatched ||
		!e.deviceReady || e.deviceDisconnectedLocked() {
		return false
	}
	ready, _ := e.appReadyLocked(now)
	s := e.session
	return ready && e.app.InstanceID == s.AppInstanceID && e.app.Mode == s.Mode && e.app.ModeGeneration == s.ModeGeneration &&
		s.Display.ID > 0 && s.Display.ID <= math.MaxInt32 &&
		e.app.Display.ID == s.Display.ID && e.app.Display.Generation == s.Display.Generation &&
		sameScreenGeometry(s.Display, *e.app.Display)
}

func (e *Engine) syncPreviewLocked(req *protocol.AppSyncRequest) *protocol.PreviewContent {
	p := &e.preview
	now := time.Now()
	dev, ok := e.dev.(previewDevice)
	if !ok || req.PreviewVisibleSinceMS <= 0 || !e.previewSessionLocked(now) {
		if p.visibleSinceMS != 0 {
			e.preemptPreviewLocked()
			p.visibleSinceMS = 0
		}
		return nil
	}
	boot := dev.PreviewBootMS()
	if req.PreviewVisibleSinceMS > boot || req.PreviewFrameMS > boot {
		e.preemptPreviewLocked()
		p.visibleSinceMS = 0
		return nil
	}
	e.initPreviewLocked()
	gap := !p.reportedAt.IsZero() && now.Sub(p.reportedAt) > previewVisibilityTTL
	if gap || p.visibleSinceMS != req.PreviewVisibleSinceMS {
		e.preemptPreviewLocked()
		p.visibleSinceMS = req.PreviewVisibleSinceMS
		p.recheck = gap || p.content.SampledAtMS < p.visibleSinceMS ||
			boot-p.content.SampledAtMS >= previewInterval.Milliseconds()
	}
	p.reportedAt = now
	p.frameMS = max(p.frameMS, req.PreviewFrameMS)
	e.schedulePreviewLocked()
	out := p.content
	return &out
}

func (e *Engine) previewIdleLocked(now time.Time) bool {
	return e.work == nil && !e.readFIFO.busy() && e.maintenanceOwner == nil &&
		e.preview.visibleSinceMS > 0 && now.Sub(e.preview.reportedAt) <= previewVisibilityTTL &&
		e.previewSessionLocked(now) && e.blockedReason == "" && !e.recovering && e.recovery == nil &&
		e.ordinaryBarrierLocked(nil, now) == nil
}

func (e *Engine) stopPreviewTimerLocked() {
	if t := e.preview.timer; t != nil {
		t.Stop()
		e.preview.timer = nil
	}
}

func (e *Engine) preemptPreviewLocked() {
	e.stopPreviewTimerLocked()
	if p := e.previewProbe; p != nil && !p.revoked {
		p.revoked = true
		p.cancel()
	}
}

func (e *Engine) wakePreviewLocked(at time.Time) {
	if e.preview.timer != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Until(at), func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.preview.timer == timer {
			e.preview.timer = nil
			e.schedulePreviewLocked()
		}
	})
	e.preview.timer = timer
}

func (e *Engine) schedulePreviewLocked() {
	p := &e.preview
	if p.visibleSinceMS == 0 {
		return
	}
	now := time.Now()
	if !e.previewIdleLocked(now) {
		e.preemptPreviewLocked()
		return
	}
	if e.previewProbe != nil {
		return
	}
	// An empty fact consumes only frames strictly before S. A frame
	// received during the read remains pending, even when reported late.
	if p.content.State == previewEmpty && !p.recheck && p.frameMS < p.content.SampledAtMS {
		e.stopPreviewTimerLocked()
		return
	}
	if now.Before(p.next) {
		e.wakePreviewLocked(p.next)
		return
	}
	e.stopPreviewTimerLocked()
	dev, ok := e.dev.(previewDevice)
	if !ok {
		return
	}
	p.next = now.Add(previewInterval)
	end := now.Add(previewRoundBudget)
	if expiry := e.effectiveSessionExpiryLocked(); expiry.Before(end) {
		end = expiry
	}
	ctx, cancel := context.WithDeadline(e.bindWorkDeviceLocked(context.Background(), e.session), end)
	probe := &previewProbe{ctx: ctx, cancel: cancel, deadline: end, session: e.session,
		display: e.session.Display, generation: e.deviceGeneration, seq: p.content.Seq}
	e.previewProbe = probe
	// A read started near the visibility limit must be cancelled even if
	// the App never reports again. A fresh beat can extend visibility.
	if stale := p.reportedAt.Add(previewVisibilityTTL + time.Nanosecond); stale.Before(end) {
		e.wakePreviewLocked(stale)
	}
	e.wg.Add(1)
	go e.runPreview(probe, dev)
}

func (e *Engine) ownsPreviewLocked(p *previewProbe, now time.Time) bool {
	return e.previewProbe == p && !p.revoked && e.session == p.session &&
		e.deviceGeneration == p.generation && e.session.Display == p.display &&
		e.preview.content.Seq == p.seq && e.previewIdleLocked(now)
}

func (e *Engine) readPreview(p *previewProbe, dev previewDevice) previewFact {
	e.mu.Lock()
	now := time.Now()
	allowed := e.ownsPreviewLocked(p, now) && now.Before(p.deadline)
	e.mu.Unlock()
	if !allowed {
		return previewFact{state: device.ForegroundUnknown}
	}
	ctx, cancel := context.WithDeadline(p.ctx, now.Add(previewReadBudget))
	defer cancel()
	end, _ := ctx.Deadline()
	f := previewFact{state: device.ForegroundUnknown, start: dev.PreviewBootMS()}
	if ctx.Err() != nil || f.start <= 0 {
		return f
	}
	state, err := dev.PreviewForeground(ctx, p.display.ID)
	f.end = dev.PreviewBootMS()
	if err == nil && ctx.Err() == nil && time.Now().Before(end) && f.end >= f.start &&
		(state == device.ForegroundPresent || state == device.ForegroundNone) {
		f.state = state
	}
	return f
}

func (e *Engine) runPreview(p *previewProbe, dev previewDevice) {
	defer e.wg.Done()
	defer p.cancel()
	f := e.readPreview(p, dev)
	if f.state == device.ForegroundNone {
		select {
		case <-p.ctx.Done():
			f.state = device.ForegroundUnknown
		case <-time.After(previewConfirmDelay):
			f = e.readPreview(p, dev)
			if f.state == device.ForegroundNone {
				f.state = previewEmpty
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.previewProbe != p {
		return
	}
	now := time.Now()
	if e.ownsPreviewLocked(p, now) {
		if !now.Before(p.deadline) {
			f.state = device.ForegroundUnknown
		}
		e.publishPreviewLocked(f, dev.PreviewBootMS())
	}
	e.previewProbe = nil
	e.stopPreviewTimerLocked()
	e.schedulePreviewLocked()
}
