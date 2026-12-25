package android

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// PreviewBootMS shares Android elapsedRealtime's clock. Zero is unavailable.
func (d *Device) PreviewBootMS() int64 {
	if d != nil && d.previewClock != nil {
		return d.previewClock()
	}
	return boottimeMilliseconds()
}

var errPreviewUnavailable = errors.New("preview foreground unavailable")

// PreviewForeground is a one-shot read on the already bound wrapper. There
// is no capability probe, process management, RPC fallback or shared client.
func (d *Device) PreviewForeground(ctx context.Context, displayID int) (string, error) {
	const unknown = device.ForegroundUnknown
	if d == nil || ctx == nil || ctx.Err() != nil || displayID <= 0 || displayID > math.MaxInt32 || !d.previewMu.TryLock() {
		return unknown, errPreviewUnavailable
	}
	defer d.previewMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return unknown, errPreviewUnavailable
	}
	base, bearer := session.endpoint()
	port, ok := strings.CutPrefix(base, "http://127.0.0.1:")
	n, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || n == 0 || port != strconv.FormatUint(n, 10) || bearer == "" {
		return unknown, errPreviewUnavailable
	}

	boot := d.PreviewBootMS()
	ms := time.Until(rpcDeadline(ctx)).Milliseconds()
	if boot <= 0 || ms < 1 || boot > math.MaxInt64-ms {
		return unknown, errPreviewUnavailable
	}
	until := boot + ms
	target := base + "/preview-foreground?display=" + strconv.Itoa(displayID) + "&until_ms=" + strconv.FormatInt(until, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return unknown, errPreviewUnavailable
	}
	setBearer(req, bearer)
	// With no proxy or reused sockets the transport cannot forward or retry
	// this GET, including after a u2 endpoint change.
	client := http.Client{
		Transport: &http.Transport{
			DisableKeepAlives:      true,
			DisableCompression:     true,
			MaxResponseHeaderBytes: 8192,
			// A private dial has no later waiter. Keep the caller's cancellation
			// and deadline even when net/http detaches its pooled dial context.
			DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, address)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return unknown, errPreviewUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > 7 || resp.Header.Get("Content-Encoding") != "" {
		return unknown, errPreviewUnavailable
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8))
	end := d.PreviewBootMS()
	currentBase, currentBearer := session.endpoint()
	if err != nil || end < boot || end >= until || ctx.Err() != nil || !d.sessionIsCurrent(session) || currentBase != base || currentBearer != bearer {
		return unknown, errPreviewUnavailable
	}
	switch state := string(payload); state {
	case device.ForegroundPresent, device.ForegroundNone, unknown:
		return state, nil
	default:
		return unknown, errPreviewUnavailable
	}
}
