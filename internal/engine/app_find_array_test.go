package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestAppFindArrayUnionAndCache(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	h.device.appEntries = []device.AppEntry{
		{Name: "Unrelated", Package: "com.a"},
		{Name: "Settings", Package: "com.android.settings"},
		{Name: "Straße", Package: "com.a"},
		{Name: "STRASSE duplicate", Package: "com.a"},
		{Name: "Other", Package: "com.other"},
	}
	find := func(p string, terms ...string) *protocol.AppView {
		t.Helper()
		res, err := h.engine.App(context.Background(), "agent", p, &protocol.AppRequest{Kind: "find", QueryTerms: terms})
		if err != nil || res == nil || res.Error != nil || res.App == nil || res.Outcome != "" {
			t.Fatalf("find = %+v, %v", res, err)
		}
		last := controlViewOf(h, time.Now()).LastWork
		if last == nil || last.OperationID != p || last.Target != "4 个关键词" {
			t.Fatalf("last work = %+v", last)
		}
		return res.App
	}
	v := find("Parray", "STRASSE", "Straße", "ANDROID.SET", "ss")
	if v.Total != 2 || len(v.Items) != 2 || v.Items[0].Package != "com.android.settings" ||
		v.Items[1].Name != "Straße" || v.Truncated == nil || *v.Truncated {
		t.Fatalf("union = %+v", v)
	}
	empty := find("Pcache", " Settings ", ".*", "missing", "missing")
	if empty.CapturedAt != v.CapturedAt || empty.Total != 0 || empty.Items == nil || len(empty.Items) != 0 ||
		empty.Truncated == nil || *empty.Truncated {
		t.Fatalf("empty = %+v", empty)
	}
	scalar := findView(h.device.appEntries, time.Now(), appFindRequest("strasse", true), 0, publicTimeFormatter{})
	if scalar.Total != 2 {
		t.Fatalf("scalar lost duplicate package: %+v", scalar)
	}
}

func TestAppFindArrayByteBoundary(t *testing.T) {
	const limit = 32 * 1024
	req := &protocol.AppRequest{Kind: "find", QueryTerms: []string{"com."}}
	entries := []device.AppEntry{
		{Name: "A", Package: "com.a"}, {Name: "duplicate", Package: "com.a"}, {Name: "B", Package: "com.b"},
	}
	now := time.Now()
	view := func() *protocol.AppView {
		return findView(entries, now, req, limit, publicTimeFormatter{})
	}
	size := func(v *protocol.AppView) int {
		t.Helper()
		body, err := protocol.JSON(v)
		if err != nil {
			t.Fatal(err)
		}
		return len(body)
	}
	entries[2].Name += strings.Repeat("x", limit-size(view()))
	if v := view(); size(v) != limit || v.Total != 2 || len(v.Items) != 2 || *v.Truncated {
		t.Fatal("exactly 32 KiB should fit both packages")
	}
	entries[2].Name += "x"
	if v := view(); v.Total != 2 || len(v.Items) != 1 || v.Items[0].Package != "com.a" || !*v.Truncated {
		t.Fatal("one excess byte should drop only the second package")
	}
}
