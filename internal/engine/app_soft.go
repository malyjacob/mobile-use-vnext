package engine

import (
	"slices"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// transferUnknownTTL bounds how long an uncertain transfer may keep a slot when
// its original session is no longer active. It matches the close-eligibility
// window: both are bounded pre-dispatch responsibilities of the same order.
const transferUnknownTTL = 5 * time.Minute

// effectiveVirtualOwnershipLocked projects one live task onto the virtual
// session's soft ownership. The live dual-display fact is the authority: any
// task outside the session display (or the control App) is shared, a task on
// the session display is borrowed only while the explicit protection record
// still matches, and every other session-display window is owned. A primary
// session never owns a user task.
func (e *Engine) effectiveVirtualOwnershipLocked(session *sessionState, task device.Task) (string, *int) {
	if session == nil || session.Mode != "virtual" || task.TaskID <= 0 {
		return TaskShared, nil
	}
	if task.DisplayID != session.Display.ID || (e.cfg.ControlPackage != "" && task.Package == e.cfg.ControlPackage) {
		return TaskShared, nil
	}
	if entry := e.sessionTaskLocked(session, task.TaskID); entry != nil &&
		entry.Ownership == TaskBorrowed &&
		(entry.Generation == "" || entry.Generation == session.Display.Generation) {
		if entry.OriginDisplay != nil {
			return TaskBorrowed, appIntPtr(*entry.OriginDisplay)
		}
		return TaskBorrowed, appIntPtr(0)
	}
	return TaskOwned, nil
}

// reconcileEscapedTasksLocked prunes only cache entries the live whole-device
// snapshot has already disproved. It never adopts, claims or commands anything:
//
//   - an entry that is now provably on another display is escaped: it stops
//     being managed by this session and its package close eligibility is
//     revoked. Android may reuse task ids, so a snapshot that still shows the
//     same id on this display is treated conservatively and kept;
//   - a borrowed entry whose window no longer exists anywhere loses its
//     protection and stops blocking end(allow_borrowed=false);
//   - an absent owned entry may be recent-only and is kept for the recents
//     verification of end.
//
// It must be called under the state lock after one complete authoritative task
// read. The caller persists asynchronously if the returned count is non-zero.
func (e *Engine) reconcileEscapedTasksLocked(session *sessionState, display device.Display, allTasks []device.Task) int {
	if session == nil || e.session != session || session.State == SessionEnded ||
		session.Mode != "virtual" || session.Display != display {
		return 0
	}
	onVirtual := map[int]bool{}
	onExternal := map[int]bool{}
	externalPkgs := map[string]bool{}
	for _, task := range allTasks {
		if task.TaskID <= 0 {
			continue
		}
		if task.DisplayID == display.ID {
			onVirtual[task.TaskID] = true
			continue
		}
		onExternal[task.TaskID] = true
		if task.Package != "" {
			externalPkgs[task.Package] = true
		}
	}
	pruned := 0
	kept := session.Tasks[:0]
	for _, entry := range session.Tasks {
		if onExternal[entry.TaskID] && !onVirtual[entry.TaskID] {
			pruned++
			revokeCloseEligibilityLocked(session, entry.Package)
			continue
		}
		absent := !onVirtual[entry.TaskID] && !onExternal[entry.TaskID]
		if entry.Ownership == TaskBorrowed && absent && !e.transferProtectsLocked(entry.TaskID) {
			pruned++
			continue
		}
		kept = append(kept, entry)
	}
	session.Tasks = kept
	for pkg := range externalPkgs {
		revokeCloseEligibilityLocked(session, pkg)
	}
	return pruned
}

// evictInactiveOwnedForCapacityLocked frees exactly one recent-only owned entry
// before a capacity refusal. It scans the bounded registry from the head and
// removes the first owned id that the live whole-device snapshot does not show
// on any display. It never evicts a live window, a borrowed protection record
// or a shared cache row.
func (e *Engine) evictInactiveOwnedForCapacityLocked(session *sessionState, allTasks []device.Task) bool {
	if session == nil || len(session.Tasks) == 0 {
		return false
	}
	live := map[int]bool{}
	for _, task := range allTasks {
		if task.TaskID > 0 {
			live[task.TaskID] = true
		}
	}
	for i, entry := range session.Tasks {
		if entry.Ownership != TaskOwned || live[entry.TaskID] {
			continue
		}
		session.Tasks = append(session.Tasks[:i], session.Tasks[i+1:]...)
		return true
	}
	return false
}

// activeCleanupReferencesTaskLocked reports an unfinished cleanup chain whose
// delete list still names this exact task. Only a pending chain keeps a transfer
// responsibility: a stopped unconfirmed record is evidence, not an active
// deleter, and must not lock the task forever.
func (e *Engine) activeCleanupReferencesTaskLocked(taskID int) bool {
	if taskID <= 0 {
		return false
	}
	if e.cleanup != nil && e.cleanup.State == protocol.CleanupPending {
		if slices.Contains(e.cleanup.checkedTaskIDs, taskID) {
			return true
		}
		if e.session != nil {
			for _, task := range e.session.Tasks {
				if task.TaskID == taskID {
					return true
				}
			}
		}
	}
	for _, r := range e.retired {
		if r == nil || r.cleanup == nil || r.cleanup.State != protocol.CleanupPending {
			continue
		}
		if slices.Contains(r.cleanup.checkedTaskIDs, taskID) {
			return true
		}
		if r.session != nil {
			for _, task := range r.session.Tasks {
				if task.TaskID == taskID {
					return true
				}
			}
		}
	}
	return false
}

// transferPruneCounts groups one protection-pool sweep by the closed reason the
// white-list event reports.
type transferPruneCounts struct {
	released    int
	bootChanged int
	expired     int
}

func (c transferPruneCounts) total() int {
	return c.released + c.bootChanged + c.expired
}

// transferSessionInactiveLocked reports whether the session that created a
// transfer is no longer the live session. A zero epoch is an older record and
// follows the live session's terminal state.
func (e *Engine) transferSessionInactiveLocked(epoch int64) bool {
	if e.session == nil || e.session.State == SessionEnded {
		return true
	}
	return epoch != 0 && e.session.Epoch != epoch
}

// pruneTransfersLocked deterministically recycles the bounded root-level task
// transfer pool. A record is dropped when:
//
//   - it was created under another phone boot: every task id of that boot has
//     lost its meaning;
//   - its responsibility is already released/not-dispatched/terminated and no
//     active pending cleanup still names the leaf;
//   - it is an unknown dispatch whose original session is no longer active,
//     carries a real timestamp and is older than transferUnknownTTL.
//
// Prepared and may-dispatch records of the live session stay: they are the
// in-flight protection that stops a concurrent delete.
func (e *Engine) pruneTransfersLocked(now time.Time, currentBootID string) transferPruneCounts {
	var counts transferPruneCounts
	if len(e.transfers) == 0 {
		return counts
	}
	kept := e.transfers[:0]
	for _, transfer := range e.transfers {
		if transfer == nil {
			continue
		}
		record := transfer.record
		if currentBootID != "" && record.BootID != "" && record.BootID != currentBootID {
			counts.bootChanged++
			continue
		}
		switch record.State {
		case TransferReleased, TransferNotDispatched, TransferTerminated:
			if !e.activeCleanupReferencesTaskLocked(record.LeafTaskID) {
				counts.released++
				continue
			}
		case TransferUnknown:
			if e.activeCleanupReferencesTaskLocked(record.LeafTaskID) {
				break
			}
			if !record.CreatedAt.IsZero() && e.transferSessionInactiveLocked(record.Epoch) &&
				now.Sub(record.CreatedAt) >= transferUnknownTTL {
				counts.expired++
				continue
			}
		}
		kept = append(kept, transfer)
	}
	e.transfers = kept
	return counts
}

// logReconciled records one live-cache reconciliation with grouped counts only.
func (e *Engine) logReconciled(origin string, displayID, count int) {
	if e.log == nil || count <= 0 {
		return
	}
	e.log.Event(eventlog.Info, "app.tasks_reconciled",
		eventlog.Str("origin", origin), eventlog.Int("display_id", displayID),
		eventlog.Int("count", count))
}

// logCleanupEscaped records the skipped escaped-task count of one closure sweep.
func (e *Engine) logCleanupEscaped(epoch int64, displayID, count int) {
	if e.log == nil || count <= 0 {
		return
	}
	origin := ""
	e.mu.Lock()
	for _, r := range e.retired {
		if r != nil && r.session != nil && r.session.Epoch == epoch {
			origin = r.session.Origin
			break
		}
	}
	e.mu.Unlock()
	e.log.Event(eventlog.Info, "cleanup.task_escaped",
		eventlog.Str("origin", origin), eventlog.Int("display_id", displayID),
		eventlog.Int("count", count))
}

// logTransferPrune records only the grouped counts and the closed reason.
func (e *Engine) logTransferPrune(counts transferPruneCounts) {
	if e.log == nil {
		return
	}
	for reason, count := range map[string]int{
		"released":     counts.released,
		"boot_changed": counts.bootChanged,
		"expired":      counts.expired,
	} {
		if count == 0 {
			continue
		}
		e.log.Event(eventlog.Info, "transfer.pruned",
			eventlog.Int("count", count), eventlog.Str("reason", reason))
	}
}

// rememberBootIdentity caches the last proven device boot id so the state lock
// can decide cross-boot transfer recycling without any device I/O.
func (e *Engine) noteBootIdentity(identity device.BootIdentity) {
	if identity.BootID == "" {
		return
	}
	e.mu.Lock()
	e.lastBootID = identity.BootID
	e.mu.Unlock()
}

// borrowedTaskIDsLocked returns the sorted deduplicated task ids of the active
// virtual session's unreturned borrowed windows.
func borrowedTaskIDsLocked(session *sessionState) []int {
	if session == nil {
		return nil
	}
	ids := make([]int, 0, len(session.Tasks))
	for _, task := range session.Tasks {
		if task.Ownership != TaskBorrowed || task.TaskID <= 0 {
			continue
		}
		if len(ids) == 0 || ids[len(ids)-1] != task.TaskID {
			ids = append(ids, task.TaskID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}