package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/transport"
)

type testListener struct {
	connections chan net.Conn
	closed      chan struct{}
	once        sync.Once
}

func (l *testListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *testListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *testListener) Addr() net.Addr { return testAddress{} }

type testAddress struct{}

func (testAddress) Network() string { return "pipe" }
func (testAddress) String() string  { return "test" }
func TestShutdownWaitsForHandlersAndScheduler(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	host, err := backend.New(&memory.Store{})
	if err != nil {
		t.Fatal(err)
	}
	handler := transport.New(host, true)
	entered, finish := make(chan struct{}), make(chan struct{})
	var finishOnce sync.Once
	t.Cleanup(func() { finishOnce.Do(func() { close(finish) }) })
	listener := &testListener{connections: make(chan net.Conn), closed: make(chan struct{})}
	server := &http.Server{BaseContext: func(net.Listener) context.Context { return ctx }, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-finish; w.WriteHeader(http.StatusOK) })}
	schedulerDone := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- serveUsing(ctx, server, handler, schedulerDone, cancel, func() error { return server.Serve(listener) })
	}()
	clientTransport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, accepted := net.Pipe()
		select {
		case listener.connections <- accepted:
			return client, nil
		case <-ctx.Done():
			_ = client.Close()
			_ = accepted.Close()
			return nil, ctx.Err()
		}
	}}
	defer clientTransport.CloseIdleConnections()
	requestDone := make(chan error, 1)
	go func() {
		res, err := (&http.Client{Transport: clientTransport}).Get("http://test/request")
		if err == nil {
			_, err = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request not started")
	}
	cancel()
	select {
	case <-listener.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("listener not closed")
	}
	select {
	case err := <-done:
		t.Fatal("returned before request completed", err)
	default:
	}
	finishOnce.Do(func() { close(finish) })
	select {
	case err := <-requestDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request did not finish")
	}
	select {
	case err := <-done:
		t.Fatal("returned before scheduler completed", err)
	default:
	}
	close(schedulerDone)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not finish")
	}
}
