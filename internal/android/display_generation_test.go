package android

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const (
	displayTestCommand = "11111111-1111-4111-8111-111111111111"
	displayTestApp     = "22222222-2222-4222-8222-222222222222"
	displayTestOther   = "33333333-3333-4333-8333-333333333333"
)

func TestProbeDisplayGenerationNames(t *testing.T) {
	const (
		primary    = "Display 12 (HWC display 0): displayName=\"\"\n"
		oldLayer   = "Display 18446744073709551614 (Virtual display): displayName=\"MobileUseAgent-" + displayTestCommand + "\"\n"
		newLayer   = "Display 23 (Virtual display): displayName=\"MobileUseAgent-" + displayTestOther + "\"\n"
		oldLogical = "mBaseDisplayInfo=DisplayInfo{\"MobileUseAgent-" + displayTestCommand + "\", displayId 61, type VIRTUAL}"
		newLogical = "mBaseDisplayInfo=DisplayInfo{\"MobileUseAgent-" + displayTestOther + "\", displayId 61, type VIRTUAL}"
	)
	for _, tc := range []struct {
		name    string
		id      int
		logical []string
		surface string
		sfid    uint64
		code    string
	}{
		{name: "generation match", id: 61, logical: []string{oldLogical}, surface: primary + oldLayer + newLayer, sfid: 18446744073709551614},
		{name: "reused ID is absent", id: 61, logical: []string{newLogical, newLogical}, surface: primary + newLayer},
		{name: "SF lag", id: 61, logical: []string{oldLogical, oldLogical}, surface: primary + newLayer, code: CodeDisplayUnknown},
		{name: "unnamed logical ID", id: 61, logical: []string{"mDisplayId=61\n", "mDisplayId=61\n"}, surface: primary + newLayer, code: CodeDisplayUnknown},
		{name: "incomplete replacement name", id: 61, logical: []string{newLogical, newLogical[:len(newLogical)-1]}, surface: primary + newLayer, code: CodeDisplayUnknown},
		{name: "missing logical listing", id: 61, logical: []string{"unreadable"}, code: CodeDisplayUnknown},
		{name: "logical ID absent", id: 61, logical: []string{"mDisplayId=0\n"}},
		{name: "logical ID disappeared during probe", id: 61, logical: []string{oldLogical, "mDisplayId=0\n"}, surface: primary},
		{name: "orphan still exists", surface: primary + oldLayer, sfid: 18446744073709551614},
		{name: "orphan absent", surface: primary + newLayer},
		{name: "orphan unreadable", surface: "unreadable", code: CodeDisplayUnknown},
		{name: "orphan truncated surface", surface: primary + "Display 23 (Virtual display):", code: CodeDisplayUnknown},
		{name: "ambiguous orphan", surface: primary + oldLayer + oldLayer, code: CodeDisplayUnknown},
		{name: "ambiguous matching ID", id: 61, logical: []string{oldLogical}, surface: primary + oldLayer + oldLayer, code: CodeDisplayUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newShizukuTestDevice(t)
			logical := tc.logical
			surfaceReads := 0
			_, ctx := bindTestGeneration(t, d, 1, func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
				if req.Kind != shizuku.KindCommand || req.AppInstance != displayTestApp || req.CreateCommand != displayTestCommand {
					t.Fatal("display probe lost its request identity")
				}
				var output string
				switch req.Command {
				case "dumpsys display":
					if len(logical) == 0 {
						t.Fatal("unexpected logical display read")
					}
					output, logical = logical[0], logical[1:]
				case "dumpsys SurfaceFlinger --display-id":
					surfaceReads++
					output = tc.surface
				default:
					t.Fatal("unexpected probe command")
				}
				return shizuku.Reply{Status: shizuku.StatusOK, ExitCode: intPointer(0), Stdout: []byte(output)}, true, nil
			})
			ctx = device.WithDisplayGeneration(device.WithAppInstance(ctx, displayTestApp), displayTestCommand)
			state, err := d.ProbeDisplay(ctx, device.DisplayTarget{ID: tc.id, Generation: displayTestCommand})
			if (err != nil) != (tc.code != "") || CodeOf(err) != tc.code || state.SFID != tc.sfid || state.Exists != (tc.sfid != 0) {
				t.Fatalf("probe = %+v, %v; want SFID %d and code %q", state, err, tc.sfid, tc.code)
			}
			wantSurfaceReads := 1
			if tc.id > 0 && tc.surface == "" {
				wantSurfaceReads = 0
			}
			if len(logical) != 0 || surfaceReads != wantSurfaceReads {
				t.Fatalf("unexpected read counts: logical reads remaining=%d, surface reads=%d", len(logical), surfaceReads)
			}
		})
	}
}

func TestPrepareShizukuDisplayRejectsNonUUID(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 1, nil)
	for _, ids := range [][2]string{{"invalid", displayTestApp}, {displayTestCommand, "invalid"}} {
		if err := d.PrepareShizukuDisplay(ctx, ids[0], ids[1]); CodeOf(err) != CodeInvalidArgs {
			t.Fatalf("invalid identity: %v", err)
		}
	}
	if bridge.callCount("") != 0 {
		t.Fatal("invalid identity reached the bridge")
	}
}

func TestPrepareShizukuDisplayRequiresGeneration(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, _ := bindTestGeneration(t, d, 2, nil)
	for _, ctx := range []context.Context{t.Context(), device.WithTransportGeneration(t.Context(), 1)} {
		if err := d.PrepareShizukuDisplay(ctx, displayTestCommand, displayTestApp); CodeOf(err) != CodeAvailability {
			t.Fatalf("unbound or stale generation: %v", err)
		}
	}
	if bridge.callCount("") != 0 {
		t.Fatal("unbound or stale request reached the bridge")
	}
}

func TestPrepareShizukuDisplayRequiresShellReply(t *testing.T) {
	for _, tc := range []struct {
		name, status, code string
		uid                int
		hasUID             bool
		callErr            error
	}{
		{name: "shell", status: shizuku.StatusOK, uid: 2000, hasUID: true},
		{name: "wrong UID", status: shizuku.StatusOK, uid: 1000, hasUID: true, code: CodeHelper},
		{name: "rejected", status: shizuku.StatusRejected, uid: 2000, hasUID: true, code: CodeHelper},
		{name: "transport unknown", callErr: errors.New("untrusted exception"), code: CodeAvailability},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newShizukuTestDevice(t)
			bridge, ctx := bindTestGeneration(t, d, 1, func(_ context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
				if req != (shizuku.Request{Kind: shizuku.KindPrepareDisplay, AppInstance: displayTestApp, CreateCommand: displayTestCommand, TimeoutMS: 8000}) || payload != nil {
					t.Fatal("unexpected display preparation request")
				}
				return shizuku.Reply{Status: tc.status, UID: tc.uid, HasUID: tc.hasUID}, true, tc.callErr
			})
			err := d.PrepareShizukuDisplay(ctx, displayTestCommand, displayTestApp)
			if (err != nil) != (tc.code != "") || CodeOf(err) != tc.code || bridge.callCount(shizuku.KindPrepareDisplay) != 1 {
				t.Fatalf("prepare: %v, want %q and one request", err, tc.code)
			}
		})
	}
}
