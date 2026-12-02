package httpapi

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestListenRejectsAnOccupiedLoopbackAddress(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy loopback port: %v", err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port

	server := New(Config{Host: "127.0.0.1", Port: port}, nil, nil)
	listener, err := server.Listen()
	if err == nil {
		if listener != nil {
			_ = listener.Close()
		}
		t.Fatal("Listen accepted an occupied loopback port")
	}
}

// TestListenAndServeAreSplit proves the listener fact is synchronous and the
// serve tail is bounded by Shutdown, so process assembly never observes a bind
// failure from a detached goroutine.
func TestListenAndServeAreSplit(t *testing.T) {
	server := New(Config{Host: "127.0.0.1", Port: 0}, nil, nil)
	listener, err := server.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	address := "http://" + listener.Addr().String()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(2 * time.Second)
	for {
		response, requestErr := client.Get(address + "/health")
		if requestErr == nil {
			_ = response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatalf("health status = %d", response.StatusCode)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("health endpoint did not become ready: %v", requestErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("Serve after Shutdown = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after Shutdown")
	}
}

func TestServeReportsAnUnexpectedListenerFailure(t *testing.T) {
	server := New(Config{Host: "127.0.0.1", Port: 0}, nil, nil)
	listener, err := server.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	select {
	case err := <-serveErr:
		if err == nil {
			t.Fatal("unexpected listener close was reported as a clean shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not report the listener failure")
	}
}
