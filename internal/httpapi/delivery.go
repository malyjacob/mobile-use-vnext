package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
)

// Large-result delivery is a bounded resource independent of the single device
// work position. The engine finishes its work before the HTTP handler writes;
// a slow client must not be able to accumulate an unbounded number of frozen
// trees or shell outputs. Queued reads reserve only when selected by the
// engine. The handler holds the slot until the write completes or fails.
const (
	deliveryMaxActive = 2
	deliveryMaxBytes  = 4 << 20
	deliveryDeadline  = 15 * time.Second

	deliveryReserveTree  = 256 << 10
	deliveryReserveImage = 1 << 20 // tree + one bounded base64 image carrier
	// A watch result carries the bounded contact-sheet JPEG (2 MiB) plus its
	// summary and envelope; the base64 carrier is bounded by the engine's
	// WatchMaxBytes budget, so 3 MiB covers the whole delivery.
	deliveryReserveWatch = 3 << 20
	// An act with watch delivers the bounded contact sheet and the final tree in
	// one response: the combined slot is the watch reserve plus the tree reserve
	// and stays inside the global 4 MiB / 2-slot limits.
	deliveryReserveActWatch = deliveryReserveWatch + deliveryReserveTree
	deliveryReserveShell    = 384 << 10
	deliveryReserveApps     = 64 << 10
	deliveryReserveDiag     = 32 << 10
)

// deliveryLimiter bounds in-flight large result deliveries.
type deliveryLimiter struct {
	mu       sync.Mutex
	active   int
	reserved int64
	changed  chan struct{}
}

// acquire preserves immediate admission for tools outside the read FIFO.
func (d *deliveryLimiter) acquire(reserve int64) (func(), bool) {
	release, _ := d.tryReserve(reserve)
	return release, release != nil
}

// readContext lets the engine decide when to try. Only a successful try
// transfers a slot to this handler. If revalidation fails the engine can
// release early, so both owners use the same idempotent release.
func (d *deliveryLimiter) readContext(ctx context.Context, reserve int64) (context.Context, func()) {
	var held func()
	ctx = engine.WithReadDelivery(ctx, func() (func(), <-chan struct{}) {
		release, changed := d.tryReserve(reserve)
		if release != nil {
			held = release
		}
		return release, changed
	})
	return ctx, func() {
		if held != nil {
			held()
		}
	}
}

// A failed check subscribes under the same lock. Even a release before
// the caller starts selecting closes the returned generation.
func (d *deliveryLimiter) tryReserve(reserve int64) (func(), <-chan struct{}) {
	if d == nil {
		return func() {}, nil
	}
	if reserve < 0 {
		reserve = 0
	}
	d.mu.Lock()
	if d.active >= deliveryMaxActive || reserve > deliveryMaxBytes-d.reserved {
		if d.changed == nil {
			d.changed = make(chan struct{})
		}
		changed := d.changed
		d.mu.Unlock()
		return nil, changed
	}
	d.active++
	d.reserved += reserve
	d.mu.Unlock()
	return sync.OnceFunc(func() {
		d.mu.Lock()
		d.active--
		d.reserved -= reserve
		if d.changed != nil {
			close(d.changed)
			d.changed = nil
		}
		d.mu.Unlock()
	}), nil
}

// stats exposes bounded counters for tests and diagnostics.
func (d *deliveryLimiter) stats() (active int, reserved int64) {
	if d == nil {
		return 0, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active, d.reserved
}

// writeJSONDelivery writes one result with a bounded send deadline. A slow
// client cannot hold a delivery slot forever; the committed engine facts are
// unaffected by the failed write.
func writeJSONDelivery(w http.ResponseWriter, status int, value any) {
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(deliveryDeadline))
	writeJSON(w, status, value)
	_ = controller.SetWriteDeadline(time.Time{})
}
