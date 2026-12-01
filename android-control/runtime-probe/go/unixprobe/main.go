//go:build linux

// Command unixprobe is the probe-only AF_UNIX peer. It listens on a filesystem
// socket inside the probe app's private files directory, sets the socket mode to
// 0600, echoes one token line and reports both sides of SO_PEERCRED. It never
// ships in a release artifact.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

const acceptBudget = 20 * time.Second

func main() {
	socketPath := flag.String("socket", "", "filesystem AF_UNIX socket path")
	flag.Parse()
	if *socketPath == "" {
		fmt.Println("error=missing_socket;errno=-1")
		os.Exit(2)
	}
	_ = os.Remove(*socketPath)
	listener, err := net.Listen("unix", *socketPath)
	if err != nil {
		fmt.Printf("error=listen;errno=%d\n", errnoNumber(err))
		os.Exit(3)
	}
	if err := os.Chmod(*socketPath, 0o600); err != nil {
		fmt.Printf("error=chmod;errno=%d\n", errnoNumber(err))
		_ = listener.Close()
		os.Exit(4)
	}
	info, err := os.Stat(*socketPath)
	if err != nil {
		fmt.Printf("error=stat;errno=%d\n", errnoNumber(err))
		_ = listener.Close()
		os.Exit(5)
	}
	fmt.Printf("listening=1\nuid=%d\nmode=%03o\n", os.Getuid(), info.Mode().Perm())
	if unixListener, ok := listener.(*net.UnixListener); ok {
		_ = unixListener.SetDeadline(time.Now().Add(acceptBudget))
	}
	conn, err := listener.Accept()
	if err != nil {
		fmt.Printf("error=accept;errno=%d\n", errnoNumber(err))
		_ = listener.Close()
		os.Exit(6)
	}
	peerUID, peerPID, credentialErr := peerCredentials(conn)
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil && line == "" {
		fmt.Printf("error=read;errno=%d\n", errnoNumber(err))
		_ = conn.Close()
		_ = listener.Close()
		os.Exit(7)
	}
	token := strings.TrimRight(line, "\r\n")
	if _, err := fmt.Fprintf(conn, "%s\n", token); err != nil {
		fmt.Printf("error=write;errno=%d\n", errnoNumber(err))
		_ = conn.Close()
		_ = listener.Close()
		os.Exit(8)
	}
	if credentialErr == nil {
		fmt.Printf("peer_uid=%d\npeer_pid=%d\n", peerUID, peerPID)
	}
	fmt.Println("echo=1")
	_ = conn.Close()
	_ = listener.Close()
	_ = os.Remove(*socketPath)
	os.Exit(0)
}

// peerCredentials reads SO_PEERCRED from the accepted connection. The UID must
// be the app UID on the app side for the same-UID claim to be meaningful.
func peerCredentials(conn net.Conn) (int, int, error) {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return -1, -1, errors.New("not a unix connection")
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return -1, -1, err
	}
	uid, pid := -1, -1
	var credentialErr error
	if err := raw.Control(func(fd uintptr) {
		credential, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if err != nil {
			credentialErr = err
			return
		}
		uid = int(credential.Uid)
		pid = int(credential.Pid)
	}); err != nil {
		return -1, -1, err
	}
	return uid, pid, credentialErr
}

// errnoNumber keeps platform error text out of the app's result page: only the
// numeric errno is reported.
func errnoNumber(err error) int {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int(errno)
	}
	return -1
}
