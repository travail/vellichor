package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

// freePort asks the OS for an available TCP port on localhost.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestServeGracefulShutdown(t *testing.T) {
	addr := freePort(t)
	blockCh := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-blockCh // holds the request open until shutdown is triggered
		w.WriteHeader(http.StatusOK)
	})

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serve(ctx, addr, handler)
	}()

	waitForListener(t, addr)

	// Start an in-flight request, then cancel ctx to trigger shutdown while
	// the request is still being handled, proving Shutdown waits for it.
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		resp, err := http.Get("http://" + addr)
		if err != nil {
			t.Errorf("GET during shutdown: %v", err)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET during shutdown status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
	}()

	time.Sleep(50 * time.Millisecond) // let the request reach the handler
	cancel()
	close(blockCh) // unblock the in-flight handler so Shutdown can complete

	select {
	case <-reqDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request did not complete before timeout")
	}

	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("serve() error = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve() did not return before timeout")
	}
}

// waitForListener polls until addr accepts connections.
func waitForListener(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server did not start listening on %s", addr)
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer(":0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout != readHeaderTimeout || srv.ReadHeaderTimeout <= 0 {
		t.Errorf("ReadHeaderTimeout = %v, want %v (> 0)", srv.ReadHeaderTimeout, readHeaderTimeout)
	}
	if srv.ReadTimeout != readTimeout || srv.ReadTimeout <= 0 {
		t.Errorf("ReadTimeout = %v, want %v (> 0)", srv.ReadTimeout, readTimeout)
	}
	if srv.WriteTimeout != writeTimeout || srv.WriteTimeout <= 0 {
		t.Errorf("WriteTimeout = %v, want %v (> 0)", srv.WriteTimeout, writeTimeout)
	}
	if srv.IdleTimeout != idleTimeout || srv.IdleTimeout <= 0 {
		t.Errorf("IdleTimeout = %v, want %v (> 0)", srv.IdleTimeout, idleTimeout)
	}
}
