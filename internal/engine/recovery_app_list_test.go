package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppListRecovery(t *testing.T) {
	refCodes := []string{
		protocol.CodeObservationGone,
		protocol.CodeObservationExpired,
		protocol.CodeObservationRetired,
		protocol.CodeObservationClaimed,
		protocol.CodeNoReadyObservation,
		protocol.CodeOperationUnknown,
		protocol.CodeOperationNotFound,
		protocol.CodeRequestClosed,
		protocol.CodeReferenceNoSession,
		protocol.CodeSessionEnded,
		protocol.CodeSessionExpired,
		protocol.CodeSessionNotFound,
		protocol.CodeStaleScreen,
	}

	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "stop overrides error",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindList,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeDeviceUnavailable,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "success empty list / truncated / foreground unknown -> nil",
			f: recoveryFacts{
				Tool:    appTool,
				AppKind: protocol.AppKindList,
			},
			want: nil,
		},
		{
			name: "task enumeration failed with recorded barrier -> W",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeDeviceUnavailable,
				Phase:     "read",
				Rec:       opRecoveryRecord{AppListDeviceBarrier: true},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "task enumeration failed with live device unavailable -> W",
			f: recoveryFacts{
				Tool:                  appTool,
				AppKind:               protocol.AppKindList,
				ErrorCode:             protocol.CodeAppListUnavailable,
				LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "task enumeration failed with live work busy -> W",
			f: recoveryFacts{
				Tool:         appTool,
				AppKind:      protocol.AppKindList,
				ErrorCode:    protocol.CodeDeviceUnavailable,
				LiveWorkBusy: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "task enumeration failed with live recovering -> W",
			f: recoveryFacts{
				Tool:           appTool,
				AppKind:        protocol.AppKindList,
				ErrorCode:      protocol.CodeDeviceUnavailable,
				LiveRecovering: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_unavailable at admission -> W",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeDeviceUnavailable,
				Phase:     "admission",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "task enumeration failed manual exec auth -> U",
			f: recoveryFacts{
				Tool:               appTool,
				AppKind:            protocol.AppKindList,
				ErrorCode:          protocol.CodeDeviceUnavailable,
				LiveManualExecAuth: true,
			},
			want: protocol.RecoveryUser(msgExecAuthManual),
		},
		{
			name: "task list read failed (device_unavailable) without barrier -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeDeviceUnavailable,
				Phase:     "read",
			},
			want: protocol.RecoveryCheckMessage(msgAppListReadFailed),
		},
		{
			name: "task list read failed (app_list_unavailable) without barrier -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeAppListUnavailable,
			},
			want: protocol.RecoveryCheckMessage(msgAppListReadFailed),
		},
		{
			name: "fifo queue timeout -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: protocol.RecoveryCheckMessage(msgFIFOWaitTimeout),
		},
		{
			name: "device_busy with blocking op -> B(b)",
			f: recoveryFacts{
				Tool:             appTool,
				AppKind:          protocol.AppKindList,
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "P7",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P7"), ""),
		},
		{
			name: "device_locked -> U",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindList,
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},
	}

	for _, code := range refCodes {
		tests = append(tests, struct {
			name string
			f    recoveryFacts
			want *protocol.Recovery
		}{
			name: "invalid ref " + code + " -> S",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindList,
				ErrorCode:       code,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				ClaimingOpID:    "P2",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		})
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planAppRecovery(tc.f)
			if got != nil && got.Call != nil && got.Call.Tool == appTool && got.Call.Arguments.Kind == protocol.AppKindList {
				t.Fatalf("%s: app.list must never point back to app.list: %+v", tc.name, got)
			}
			if got != nil && got.Call != nil && got.Call.Tool == appTool && got.Call.Arguments.Kind == protocol.AppKindFind {
				t.Fatalf("%s: app.list must never recurse to app.find: %+v", tc.name, got)
			}
			assertAppRecovery(t, tc.name, got, tc.want)
		})
	}
}
