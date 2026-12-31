package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppFindRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "stop overrides error",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindFind,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeAppListUnavailable,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "success cache hit / empty / no match / truncated -> nil",
			f: recoveryFacts{
				Tool:    appTool,
				AppKind: protocol.AppKindFind,
			},
			want: nil,
		},
		{
			name: "app_list_unavailable unproven device blocker -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindFind,
				ErrorCode: protocol.CodeAppListUnavailable,
			},
			want: protocol.RecoveryCheckMessage(msgAppFindListUnavailable),
		},
		{
			name: "app_list_unavailable proven device barrier -> W",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindFind,
				ErrorCode: protocol.CodeAppListUnavailable,
				Rec:       opRecoveryRecord{AppListDeviceBarrier: true},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "app_list_unavailable live device unavailable -> W",
			f: recoveryFacts{
				Tool:                  appTool,
				AppKind:               protocol.AppKindFind,
				ErrorCode:             protocol.CodeAppListUnavailable,
				LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "app_list_unavailable manual exec auth -> U",
			f: recoveryFacts{
				Tool:               appTool,
				AppKind:            protocol.AppKindFind,
				ErrorCode:          protocol.CodeAppListUnavailable,
				LiveManualExecAuth: true,
			},
			want: protocol.RecoveryUser(msgExecAuthManual),
		},
		{
			name: "fifo queue timeout -> C",
			f: recoveryFacts{
				Tool:        appTool,
				AppKind:     protocol.AppKindFind,
				ErrorCode:   protocol.CodeDeviceBusy,
				ErrorReason: "queue_timeout",
			},
			want: protocol.RecoveryCheckMessage(msgFIFOWaitTimeout),
		},
		{
			name: "fifo queue full / device_busy without blocking op -> W",
			f: recoveryFacts{
				Tool:        appTool,
				AppKind:     protocol.AppKindFind,
				ErrorCode:   protocol.CodeDeviceBusy,
				ErrorReason: "queue_full",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_busy with blocking op -> B(b)",
			f: recoveryFacts{
				Tool:             appTool,
				AppKind:          protocol.AppKindFind,
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "P12",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P12"), ""),
		},
		{
			name: "device_unavailable -> W",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindFind,
				ErrorCode: protocol.CodeDeviceUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "control_unavailable -> U",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindFind,
				ErrorCode: protocol.CodeControlUnavailable,
			},
			want: protocol.RecoveryUser(msgControlUnavailable),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planAppRecovery(tc.f)
			if got != nil && got.Call != nil && got.Call.Tool == appTool && got.Call.Arguments.Kind == protocol.AppKindFind {
				t.Fatalf("%s: app.find must never point back to app.find: %+v", tc.name, got)
			}
			assertAppRecovery(t, tc.name, got, tc.want)
		})
	}
}
