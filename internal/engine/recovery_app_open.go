package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppOpenNotFound          = "Select an installed application before opening it."
	msgAppOpenPrimaryForeground = "Check the user's active task before attempting to move it."
	msgAppOpenForegroundUnknown = "Confirm which task is in use on the primary display."
	msgAppOpenLaunchFailed      = "Check whether the app can be launched before trying again."
	msgAppOpenVerifyLanding     = "Verify where the application opened before launching it again."
)

// planAppOpenRecovery implements app/open.md.
func planAppOpenRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeAppNotFound:
		return recFind(msgAppOpenNotFound)
	case protocol.CodeOpenPrimaryForeground:
		return recC(msgAppOpenPrimaryForeground)
	case protocol.CodeForegroundUnknown:
		return recC(msgAppOpenForegroundUnknown)
	case protocol.CodeAppLaunchFailed:
		if f.Outcome == OutcomeUncertain {
			return nil
		}
		return recC(msgAppOpenLaunchFailed)
	case protocol.CodeAppMoved, protocol.CodeTaskFocus, protocol.CodeAppLaunchUnknown:
		return appListOrCheck(f, protocol.AppScopeSession, msgAppOpenVerifyLanding)
	default:
		return nil
	}
}
