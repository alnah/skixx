package egress_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

func TestCDPRelayForwardsTCP(t *testing.T) {
	var listenConfig net.ListenConfig
	target, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen target: %v", err)
	}
	defer func() { _ = target.Close() }()
	go func() {
		conn, acceptErr := target.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = io.Copy(conn, conn)
	}()
	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen relay: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	relay := &egress.CDPRelay{Target: target.Addr().String()}
	go func() { done <- relay.Serve(ctx, listener) }()

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial relay: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write relay: %v", err)
	}
	buffer := make([]byte, 4)
	if _, err := io.ReadFull(conn, buffer); err != nil {
		t.Fatalf("read relay: %v", err)
	}
	if string(buffer) != "ping" {
		t.Fatalf("relay response = %q", buffer)
	}
	_ = conn.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("relay Serve() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("relay Serve() did not stop")
	}
}

func TestCDPRelayRejectsInvalidTarget(t *testing.T) {
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen relay: %v", err)
	}
	relay := &egress.CDPRelay{Target: "invalid"}
	if err := relay.Serve(context.Background(), listener); err == nil {
		t.Fatal("Serve(invalid target) error = nil")
	}
}

func TestCDPRelayNilListener(t *testing.T) {
	relay := &egress.CDPRelay{Target: "127.0.0.1:1"}
	if err := relay.Serve(context.Background(), nil); err == nil {
		t.Fatal("Serve(nil listener) error = nil")
	}
}
