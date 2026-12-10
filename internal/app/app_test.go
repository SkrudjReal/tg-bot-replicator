package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestTransportLifecycle(t *testing.T) {
	// The server itself permits a five-second graceful drain. Keep the test's
	// outer deadline longer and isolate its HTTP connections from the global pool.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	setReady := make(chan func(bool), 1)
	fail := make(chan struct{})
	wantErr := errors.New("synthetic transport failure")
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, ln, http.NotFoundHandler(), func(ctx context.Context, ready func(bool)) error {
			setReady <- ready
			select {
			case <-fail:
				return wantErr
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	var readiness func(bool)
	select {
	case readiness = <-setReady:
	case <-ctx.Done():
		t.Fatal("transport did not start")
	}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := http.Client{Timeout: time.Second, Transport: transport}
	check := func(path string, status int) {
		t.Helper()
		resp, err := client.Get("http://" + ln.Addr().String() + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s: got %d, want %d", path, resp.StatusCode, status)
		}
	}
	check("/healthz", 200)
	check("/readyz", 503)
	readiness(true)
	check("/readyz", 200)
	readiness(false)
	check("/readyz", 503)
	close(fail)
	select {
	case err := <-done:
		if !errors.Is(err, wantErr) {
			t.Errorf("lost fatal error: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("server did not stop")
	}
	if conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
		conn.Close()
		t.Error("listener still open")
	}
}
