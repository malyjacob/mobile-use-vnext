//go:build linux

package shizuku

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// listenPlatform creates the private Unix listener. The parent directory is
// restricted to 0700 and the socket to 0600. An existing socket is treated as
// stale and replaced; any other existing file type is rejected without being
// removed.
func listenPlatform(path string) (net.Listener, error) {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fixedError(CodeUnavailable, "the bridge directory could not be created", err)
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return nil, fixedError(CodeUnavailable, "the bridge directory is not readable", err)
	}
	if !info.IsDir() {
		return nil, fixedError(CodeUnavailable, "the bridge directory is not a directory", nil)
	}
	if err := os.Chmod(directory, 0o700); err != nil {
		return nil, fixedError(CodeUnavailable, "the bridge directory could not be restricted", err)
	}

	existing, err := os.Lstat(path)
	switch {
	case err == nil:
		if existing.Mode()&os.ModeSocket == 0 {
			return nil, fixedError(CodeInvalidArgument,
				"the bridge socket path exists and is not a socket", nil)
		}
		if err := os.Remove(path); err != nil {
			return nil, fixedError(CodeUnavailable, "the stale bridge socket could not be removed", err)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, fixedError(CodeUnavailable, "the bridge socket path is not readable", err)
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fixedError(CodeUnavailable, "the bridge socket could not be created", err)
	}
	unixListener, ok := listener.(*net.UnixListener)
	if !ok {
		_ = listener.Close()
		return nil, fixedError(CodeUnavailable, "the bridge socket is not a unix listener", nil)
	}
	// The package removes the socket only after proving the path is still a
	// socket, never through an unconditional unlink-on-close.
	unixListener.SetUnlinkOnClose(false)
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, fixedError(CodeUnavailable, "the bridge socket could not be restricted", err)
	}
	return unixListener, nil
}

// removeBridgeSocket removes only a socket. An unknown non-socket at the same
// path is left in place.
func removeBridgeSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return nil
	}
	return os.Remove(path)
}

// checkPeer requires the connecting process to have the same UID as the device
// service. On Android both sides run as the project App UID.
func checkPeer(conn net.Conn) error {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return fixedError(CodeAuthentication, "the bridge peer is not a unix connection", nil)
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return fixedError(CodeAuthentication, "the bridge peer credentials are unavailable", err)
	}
	var credentials *unix.Ucred
	var credentialsErr error
	if err := raw.Control(func(fd uintptr) {
		credentials, credentialsErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return fixedError(CodeAuthentication, "the bridge peer credentials are unavailable", err)
	}
	if credentialsErr != nil {
		return fixedError(CodeAuthentication, "the bridge peer credentials are unavailable", credentialsErr)
	}
	if credentials == nil || credentials.Uid != uint32(os.Getuid()) {
		return fixedError(CodeAuthentication, "the bridge peer uid does not match the service uid", nil)
	}
	return nil
}
