package android

import (
	"context"
	"strconv"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
)

// Timespec.Nano already includes whole seconds.
func bootMillis(nanos int64) int64 { return nanos / int64(time.Millisecond) }

// SampleVisual keeps the original work binding. The absolute deadline also
// covers waiting for the bridge's serial lane.
func (d *Device) SampleVisual(ctx context.Context, q device.VisualRequest) (device.VisualSample, error) {
	var empty device.VisualSample
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return empty, err
	}
	if !q.Valid() || !visualDisplayBound(q.Display, device.DisplayGenerationOf(ctx)) || device.AppInstanceOf(ctx) == "" {
		return empty, newErr(CodeInvalidArgs, "invalid sample binding", nil)
	}
	until, ms := visualBudget(ctx)
	if ms < 1 {
		return empty, context.DeadlineExceeded
	}
	reply, sent, err := d.callShizuku(ctx, session, shizuku.Request{
		Kind: shizuku.KindVisualSample, Command: shizuku.VisualCommand(q, until),
		SFID: strconv.FormatUint(q.Display.SFID, 10), TimeoutMS: ms,
	}, nil)
	if err != nil {
		return empty, err
	}
	if reply.Status == shizuku.StatusTimeout || ctx.Err() != nil {
		return empty, context.DeadlineExceeded
	}
	uid, locked := session.lockedUID()
	if !sent || !d.sessionIsCurrent(session) || reply.Status != shizuku.StatusOK ||
		!locked || !reply.HasUID || uid != reply.UID || reply.ExitCode == nil || *reply.ExitCode != 0 ||
		len(reply.Stderr) != 0 {
		return empty, newErr(CodeAvailability, "sample unavailable", nil)
	}
	if q.Track == device.VisualGeometry {
		if len(reply.Stdout) != 0 {
			return empty, imaging.ErrInvalidSource
		}
		return empty, nil
	}
	return imaging.DecodeVisual(q, reply.Stdout)
}

func visualDisplayBound(d device.Display, create string) bool {
	// The primary generation belongs to mode selection, never to a virtual
	// display create command. Keep it in the sample for pair validation.
	if d.Generation == "" {
		return false
	}
	if d.ID == 0 {
		return create == ""
	}
	return d.ID > 0 && d.Generation == create
}

func visualBudget(ctx context.Context) (int64, int) {
	boot := boottimeMilliseconds()
	deadline, ok := ctx.Deadline()
	ms := min(int64(2000), time.Until(deadline).Milliseconds())
	if !ok || boot <= 0 || ms < 1 {
		return 0, 0
	}
	return boot + ms, int(ms)
}
