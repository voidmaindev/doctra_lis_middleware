package tcp

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
)

const (
	testConnString  = "192.168.0.77"
	testHeartbeat   = "\x02"
	testMessage     = "\x0bMSH|^~\\&|||||20150120161704||ORU^R01|1|P|2.3.1||||||UNICODE\r\x1c\r"
	testWaitTimeout = 5 * time.Second
	testWritePause  = 50 * time.Millisecond
)

// fakeDevice is a device that acts as a TCP server: it accepts one connection per entry of sessions,
// writes that entry's chunks and closes the connection.
type fakeDevice struct {
	listener net.Listener
	done     chan struct{}
}

func startFakeDevice(t *testing.T, sessions [][]string) *fakeDevice {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start the fake device: %v", err)
	}

	device := &fakeDevice{listener: listener, done: make(chan struct{})}
	go device.serve(sessions)
	t.Cleanup(func() { listener.Close() })

	return device
}

func (d *fakeDevice) serve(sessions [][]string) {
	defer close(d.done)

	for _, chunks := range sessions {
		conn, err := d.listener.Accept()
		if err != nil {
			return
		}
		for _, chunk := range chunks {
			if _, err := conn.Write([]byte(chunk)); err != nil {
				break
			}
			time.Sleep(testWritePause)
		}
		conn.Close()
	}
}

// received collects what the TCP layer pushes on RcvChannel, releasing each read like the app does.
type received struct {
	mu          sync.Mutex
	data        string
	connStrings map[string]bool
}

func collect(tcp *TCP) *received {
	rcv := &received{connStrings: map[string]bool{}}
	go func() {
		for msg := range tcp.RcvChannel {
			rcv.mu.Lock()
			rcv.data += string(msg.Data)
			rcv.connStrings[msg.ConnString] = true
			rcv.mu.Unlock()
			msg.Wg.Done()
		}
	}()

	return rcv
}

func TestDialAndRead(t *testing.T) {
	tests := []struct {
		name     string
		sessions [][]string
		wantData string
	}{
		{
			name:     "heartbeat and message are read until the device closes",
			sessions: [][]string{{testHeartbeat, testMessage, testHeartbeat}},
			wantData: testHeartbeat + testMessage + testHeartbeat,
		},
		{
			name:     "a second call reconnects after the device closed the first connection",
			sessions: [][]string{{testMessage}, {testHeartbeat, testMessage}},
			wantData: testMessage + testHeartbeat + testMessage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			device := startFakeDevice(t, tt.sessions)
			tcp := NewTCP(&log.Logger{Disabled: true}, nil)
			rcv := collect(tcp)

			for range tt.sessions {
				if err := tcp.DialAndRead(testConnString, device.listener.Addr().String()); err != nil {
					t.Fatalf("DialAndRead() error = %v", err)
				}
			}

			select {
			case <-device.done:
			case <-time.After(testWaitTimeout):
				t.Fatal("the fake device did not finish")
			}

			rcv.mu.Lock()
			defer rcv.mu.Unlock()
			if rcv.data != tt.wantData {
				t.Errorf("received %q, want %q", rcv.data, tt.wantData)
			}
			if len(rcv.connStrings) != 1 || !rcv.connStrings[testConnString] {
				t.Errorf("received under %v, want only %q", rcv.connStrings, testConnString)
			}
			if tcp.GetConn(testConnString) == nil {
				t.Errorf("GetConn(%q) = nil, want the dialed connection", testConnString)
			}
		})
	}
}

func TestDialAndReadFailsWhenNothingListens(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve a port: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("failed to free the port: %v", err)
	}

	tcp := NewTCP(&log.Logger{Disabled: true}, nil)

	if err := tcp.DialAndRead(testConnString, address); err == nil {
		t.Fatal("DialAndRead() error = nil, want a connection error")
	}
	if tcp.GetConn(testConnString) != nil {
		t.Errorf("GetConn(%q) != nil after a failed dial", testConnString)
	}
}
