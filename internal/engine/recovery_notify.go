package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English message for notify recovery (notify.md).
const msgNotifyUnavailable = "Check whether the notification was saved before sending it again."

// planNotifyRecovery implements notify.md.
func planNotifyRecovery(f recoveryFacts) *protocol.Recovery {
	if f.ErrorCode == protocol.CodeNotificationUnavailable {
		return recC(msgNotifyUnavailable)
	}
	return nil
}
