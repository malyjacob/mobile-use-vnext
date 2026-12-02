// Package process holds the small startup primitives shared by the two Go
// binaries hosted by the control App. It owns no session, device or delivery
// authority: it only writes the single readiness line and watches the keepalive
// stdin pipe that ties a child lifetime to its supervisor.
package process

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
)

// ReadyReceipt is the one controlled JSON line a child writes to stdout after
// its listener is bound. It never carries a token, a path or any free text.
type ReadyReceipt struct {
	Ready           bool   `json:"ready"`
	Role            string `json:"role"`
	InstanceID      string `json:"instance_id"`
	PID             int    `json:"pid"`
	Listen          string `json:"listen"`
	ReleaseVersion  string `json:"release_version"`
	ContractVersion string `json:"contract_version"`
}

// NewReadyReceipt fills the fixed readiness identity for the current process.
func NewReadyReceipt(role, instanceID, listen, releaseVersion, contractVersion string) ReadyReceipt {
	return ReadyReceipt{
		Ready:           true,
		Role:            role,
		InstanceID:      instanceID,
		PID:             os.Getpid(),
		Listen:          listen,
		ReleaseVersion:  releaseVersion,
		ContractVersion: contractVersion,
	}
}

// WriteReady writes exactly one newline-terminated JSON object. The caller
// writes it only once, after a successful listen and before serving.
func WriteReady(writer io.Writer, receipt ReadyReceipt) error {
	if writer == nil {
		return errors.New("process: readiness writer is required")
	}
	if !receipt.Ready || receipt.Role == "" || receipt.InstanceID == "" || receipt.Listen == "" ||
		receipt.ReleaseVersion == "" || receipt.ContractVersion == "" {
		return errors.New("process: incomplete readiness receipt")
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	_, err = writer.Write(append(data, '\n'))
	return err
}

// WatchStdinEOF cancels the process context when the keepalive stdin reaches
// EOF or reports a read error. The supervisor holds the only write end, so an
// App process death closes it in the kernel and follows the same bounded
// graceful path as SIGTERM. Input bytes are ignored: the pipe is a liveness
// carrier, not a command channel.
func WatchStdinEOF(ctx context.Context, stdin io.Reader, cancel context.CancelFunc) {
	if ctx == nil || stdin == nil || cancel == nil {
		return
	}
	buffer := make([]byte, 256)
	for {
		n, err := stdin.Read(buffer)
		if err != nil {
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		default:
		}
		if n == 0 {
			// A reader that returns no data and no error cannot carry a
			// liveness fact; do not spin the process on it.
			cancel()
			return
		}
	}
}

// NewUUID returns a random RFC 4122 version 4 UUID in canonical lowercase form.
func NewUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" +
		encoded[16:20] + "-" + encoded[20:32], nil
}
