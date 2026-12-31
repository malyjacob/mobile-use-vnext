package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English messages for shell recovery (shell.md).
const (
	msgShellRootUnavailable   = "Ask the user to check whether the required root access is available."
	msgShellStartFailed       = "Check command availability and execution permissions."
	msgShellResultUnconfirmed = "Verify the command's effects before issuing it again."
	msgShellOutputUnavailable = "Verify the result independently. Do not rerun the command just to recover output."
)

// planShellRecovery implements shell.md.
func planShellRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}

	switch f.ErrorCode {
	case protocol.CodeRootUnavailable:
		return recU(msgShellRootUnavailable)
	case protocol.CodeShellStartFailed:
		return recC(msgShellStartFailed)
	case protocol.CodeShellUnknown:
		return recC(msgShellResultUnconfirmed)
	case protocol.CodeShellOutput:
		return recC(msgShellOutputUnavailable)
	}

	if f.Outcome == OutcomeUncertain {
		return recC(msgShellResultUnconfirmed)
	}

	if f.ErrorCode == "" {
		return nil
	}

	return planCommonAdmission(f, false)
}
