package ui

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/alexus282/ByeByeRKN-Windows/control"
	"github.com/alexus282/ByeByeRKN-Windows/engine"
)

// Use a private pipe with a synthetic service. Never connect to the installed
// service or start a real VPN. Each accepted pipe represents a new service.
func TestRemoteRepeatedRestarts(t *testing.T) {
	pipe := fmt.Sprintf(`\\.\pipe\bbr-restart-%d-%d`, os.Getpid(), time.Now().UnixNano())
	listener, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dial := func(timeout time.Duration) (*control.Client, error) { return control.DialPipe(pipe, timeout) }
	connections := make(chan net.Conn, 3)
	go func() {
		defer close(connections)
		for range 3 {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if err := json.NewEncoder(conn).Encode(control.Message{Type: control.MsgHello}); err != nil {
				conn.Close()
				return
			}
			connections <- conn
		}
	}()
	accept := func() net.Conn {
		t.Helper()
		select {
		case conn := <-connections:
			if conn == nil {
				t.Fatal("listener stopped")
			}
			t.Cleanup(func() { conn.Close() })
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			return conn
		case <-time.After(3 * time.Second):
			t.Fatal("no reconnect")
		}
		return nil
	}
	client, err := dial(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	b := &remoteBackend{client: client, online: true}
	defer b.Close()
	status := make(chan string, 16)
	b.SetHandlers(func(s engine.Status) { status <- s.Text }, nil, nil)
	go b.watch(client, dial, time.Millisecond)
	sendState := func(conn net.Conn, running bool) {
		t.Helper()
		msg := control.Message{Type: control.MsgStatus, Running: running, Status: &control.Status{Text: "received"}}
		if err := json.NewEncoder(conn).Encode(msg); err != nil {
			t.Fatal(err)
		}
		deadline := time.After(3 * time.Second)
		for {
			select {
			case text := <-status:
				if text == "received" {
					return
				}
			case <-deadline:
				t.Fatal("status not delivered")
			}
		}
	}
	first := accept()
	sendState(first, true)
	first.Close()
	second := accept()
	var request control.Request
	if err := json.NewDecoder(second).Decode(&request); err != nil || request.Cmd != control.CmdConnect {
		t.Fatalf("expected resume: %v, %v", request, err)
	}
	sendState(second, true)
	sendState(second, false)
	second.Close()
	third := accept()
	sendState(third, false)
	// A user command serves as a barrier. It must not be preceded by an
	// unsolicited connect after the user disconnected before the outage.
	go b.Disconnect()
	if err := json.NewDecoder(third).Decode(&request); err != nil || request.Cmd != control.CmdDisconnect {
		t.Fatalf("unexpected resume: %v, %v", request, err)
	}
}
