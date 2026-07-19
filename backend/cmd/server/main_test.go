package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestRequireEnv(t *testing.T) {
	t.Run("returns the value when set", func(t *testing.T) {
		t.Setenv("VELLICHOR_TEST_VAR", "value")

		got, err := requireEnv("VELLICHOR_TEST_VAR")
		if err != nil {
			t.Fatalf("requireEnv() error = %v, want nil", err)
		}
		if got != "value" {
			t.Errorf("requireEnv() = %q, want %q", got, "value")
		}
	})

	t.Run("errors when unset", func(t *testing.T) {
		os.Unsetenv("VELLICHOR_TEST_VAR_UNSET")

		if _, err := requireEnv("VELLICHOR_TEST_VAR_UNSET"); err == nil {
			t.Fatal("requireEnv() error = nil, want error")
		}
	})

	t.Run("errors when empty", func(t *testing.T) {
		t.Setenv("VELLICHOR_TEST_VAR_EMPTY", "")

		if _, err := requireEnv("VELLICHOR_TEST_VAR_EMPTY"); err == nil {
			t.Fatal("requireEnv() error = nil, want error")
		}
	})
}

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
