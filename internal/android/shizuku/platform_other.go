//go:build !linux

package shizuku

import "net"

// listenPlatform is unsupported outside Linux; Listen returns the fixed
// ErrUnsupportedPlatform before touching the filesystem.
func listenPlatform(_ string) (net.Listener, error) {
	return nil, ErrUnsupportedPlatform
}

func removeBridgeSocket(_ string) error { return nil }

func checkPeer(_ net.Conn) error { return ErrUnsupportedPlatform }
