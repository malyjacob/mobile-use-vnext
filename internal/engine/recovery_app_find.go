package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppFindListUnavailable = "Check the application name against any available app list before continuing."
)

// planAppFindRecovery implements app/find.md. It never emits Find pointing back
// to itself and never echoes the query.
func planAppFindRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	if f.ErrorCode == "" {
		return nil
	}
	if f.ErrorCode == protocol.CodeAppListUnavailable {
		if f.LiveManualExecAuth {
			return recU(msgExecAuthManual)
		}
		if f.Rec.AppListDeviceBarrier ||
			f.LiveDeviceUnavailable ||
			f.LiveRecovering ||
			f.LiveLedgerUnavailable ||
			f.LiveControlSyncPending {
			return recW(f, "")
		}
		return recC(msgAppFindListUnavailable)
	}
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}
	return nil
}
