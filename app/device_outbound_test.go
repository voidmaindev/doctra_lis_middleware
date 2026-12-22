package app

import (
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/model"
	"github.com/voidmaindev/doctra_lis_middleware/tcp"
)

const (
	testAnalyzerAddress = "192.168.0.60"
	testAnalyzerPort    = "5100"
	testOtherAddress    = "192.168.0.61"
)

func TestOutboundTargets(t *testing.T) {
	tests := []struct {
		name    string
		devices []model.Device
		active  map[string]bool
		want    []outboundTarget
	}{
		{
			name:    "no devices",
			devices: nil,
			want:    []outboundTarget{},
		},
		{
			name:    "device with a port is dialed at address:port",
			devices: []model.Device{{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort}},
			want:    []outboundTarget{{connString: testAnalyzerAddress, address: "192.168.0.60:5100"}},
		},
		{
			name:    "device without a port connects to us and is skipped",
			devices: []model.Device{{NetAddress: testAnalyzerAddress}},
			want:    []outboundTarget{},
		},
		{
			name:    "blank port is skipped",
			devices: []model.Device{{NetAddress: testAnalyzerAddress, NetPort: "  "}},
			want:    []outboundTarget{},
		},
		{
			name:    "device without an address is skipped",
			devices: []model.Device{{NetPort: testAnalyzerPort}},
			want:    []outboundTarget{},
		},
		{
			name:    "spaces around address and port are trimmed",
			devices: []model.Device{{NetAddress: " 192.168.0.60 ", NetPort: " 5100 "}},
			want:    []outboundTarget{{connString: testAnalyzerAddress, address: "192.168.0.60:5100"}},
		},
		{
			name:    "device that is already served is skipped",
			devices: []model.Device{{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort}},
			active:  map[string]bool{testAnalyzerAddress: true},
			want:    []outboundTarget{},
		},
		{
			name: "only the unserved device is returned",
			devices: []model.Device{
				{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort},
				{NetAddress: testOtherAddress, NetPort: "5200"},
			},
			active: map[string]bool{testAnalyzerAddress: true},
			want:   []outboundTarget{{connString: testOtherAddress, address: "192.168.0.61:5200"}},
		},
		{
			name: "first device wins when two share an address",
			devices: []model.Device{
				{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort},
				{NetAddress: testAnalyzerAddress, NetPort: "5200"},
			},
			want: []outboundTarget{{connString: testAnalyzerAddress, address: "192.168.0.60:5100"}},
		},
		{
			name:    "IPv6 address is bracketed",
			devices: []model.Device{{NetAddress: "fe80::1", NetPort: testAnalyzerPort}},
			want:    []outboundTarget{{connString: "fe80::1", address: "[fe80::1]:5100"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := outboundTargets(tt.devices, tt.active)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("outboundTargets() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOutboundConnectionsClaimAndRelease(t *testing.T) {
	devices := []model.Device{{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort}}
	want := []outboundTarget{{connString: testAnalyzerAddress, address: "192.168.0.60:5100"}}

	steps := []struct {
		name    string
		release bool
		want    []outboundTarget
	}{
		{name: "first claim returns the device", want: want},
		{name: "second claim returns nothing while it is served", want: []outboundTarget{}},
		{name: "claim after release returns the device again", release: true, want: want},
	}

	now := time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC)

	connections := newOutboundConnections()
	for _, step := range steps {
		if step.release {
			connections.release(testAnalyzerAddress)
		}
		got := connections.claim(devices, now)
		if !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: claim() = %v, want %v", step.name, got, step.want)
		}
	}
}

func TestOutboundConnectionsRecordDial(t *testing.T) {
	steps := []struct {
		name       string
		connString string
		dialFailed bool
		want       bool
	}{
		{name: "first failure is reported", connString: testAnalyzerAddress, dialFailed: true, want: true},
		{name: "repeated failure is not reported", connString: testAnalyzerAddress, dialFailed: true, want: false},
		{name: "failure of another device is reported", connString: testOtherAddress, dialFailed: true, want: true},
		{name: "success is not reported", connString: testAnalyzerAddress, dialFailed: false, want: false},
		{name: "failure after a success is reported again", connString: testAnalyzerAddress, dialFailed: true, want: true},
	}

	connections := newOutboundConnections()
	for _, step := range steps {
		got := connections.recordDial(step.connString, step.dialFailed)
		if got != step.want {
			t.Errorf("%s: recordDial() = %v, want %v", step.name, got, step.want)
		}
	}
}

func TestReconnectDelay(t *testing.T) {
	tests := []struct {
		name       string
		rejections int
		want       time.Duration
	}{
		{name: "no rejection waits one rescan interval", rejections: 0, want: 10 * time.Second},
		{name: "first rejection doubles the pause", rejections: 1, want: 20 * time.Second},
		{name: "second rejection", rejections: 2, want: 40 * time.Second},
		{name: "third rejection", rejections: 3, want: 80 * time.Second},
		{name: "fourth rejection", rejections: 4, want: 160 * time.Second},
		{name: "fifth rejection is capped", rejections: 5, want: 5 * time.Minute},
		{name: "many rejections stay at the cap", rejections: 1000, want: 5 * time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reconnectDelay(tt.rejections)
			if got != tt.want {
				t.Errorf("reconnectDelay(%d) = %s, want %s", tt.rejections, got, tt.want)
			}
		})
	}
}

func TestOutboundConnectionsRecordClose(t *testing.T) {
	steps := []struct {
		name       string
		connString string
		lasted     time.Duration
		want       time.Duration
	}{
		{name: "connection closed right away", connString: testAnalyzerAddress, lasted: 0, want: 20 * time.Second},
		{name: "closed right away again", connString: testAnalyzerAddress, lasted: time.Second, want: 40 * time.Second},
		{name: "just under the stable age still counts as rejected", connString: testAnalyzerAddress, lasted: 29 * time.Second, want: 80 * time.Second},
		{name: "another device has its own count", connString: testOtherAddress, lasted: 0, want: 20 * time.Second},
		{name: "connection that lasted starts over", connString: testAnalyzerAddress, lasted: 30 * time.Second, want: 10 * time.Second},
		{name: "rejection after a connection that lasted", connString: testAnalyzerAddress, lasted: 0, want: 20 * time.Second},
		{name: "long connection starts over", connString: testAnalyzerAddress, lasted: 8 * time.Hour, want: 10 * time.Second},
	}

	now := time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC)

	connections := newOutboundConnections()
	for _, step := range steps {
		got := connections.recordClose(step.connString, step.lasted, now)
		if got != step.want {
			t.Errorf("%s: recordClose() = %s, want %s", step.name, got, step.want)
		}
	}
}

func TestOutboundConnectionsClaimWaitsForRetryTime(t *testing.T) {
	devices := []model.Device{
		{NetAddress: testAnalyzerAddress, NetPort: testAnalyzerPort},
		{NetAddress: testOtherAddress, NetPort: testAnalyzerPort},
	}
	analyzer := outboundTarget{connString: testAnalyzerAddress, address: "192.168.0.60:5100"}
	other := outboundTarget{connString: testOtherAddress, address: "192.168.0.61:5100"}

	closedAt := time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC)

	// The analyzer closed its connection right away (pause 20 s); the other device is not connected yet.
	connections := newOutboundConnections()
	connections.claim(devices[:1], closedAt)
	connections.recordClose(testAnalyzerAddress, 0, closedAt)
	connections.release(testAnalyzerAddress)

	steps := []struct {
		name  string
		after time.Duration
		want  []outboundTarget
	}{
		{name: "only the other device is dialed during the pause", after: 10 * time.Second, want: []outboundTarget{other}},
		{name: "nothing is dialed just before the pause ends", after: 20*time.Second - time.Millisecond, want: []outboundTarget{}},
		{name: "the analyzer is dialed when the pause ends", after: 20 * time.Second, want: []outboundTarget{analyzer}},
	}

	for _, step := range steps {
		got := connections.claim(devices, closedAt.Add(step.after))
		if !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: claim() = %v, want %v", step.name, got, step.want)
		}
	}
}

// startRejectingAnalyzer starts a fake analyzer that accepts one connection and closes it at
// once, the way the Mindray BC-30s rejects a quick reconnect. It returns the listener and its port.
func startRejectingAnalyzer(t *testing.T) (net.Listener, string) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start the fake analyzer: %v", err)
	}

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}()

	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to get the fake analyzer port: %v", err)
	}

	return listener, port
}

func TestServeOutboundDeviceBacksOffAfterRejectedConnection(t *testing.T) {
	const fakeAnalyzerHost = "127.0.0.1"

	listener, port := startRejectingAnalyzer(t)
	defer listener.Close()

	devices := []model.Device{{NetAddress: fakeAnalyzerHost, NetPort: port}}
	target := outboundTarget{connString: fakeAnalyzerHost, address: listener.Addr().String()}

	logger := &log.Logger{Disabled: true}
	application := &DeviceServerApplication{
		Log:      logger,
		TCP:      tcp.NewTCP(logger, nil),
		outbound: newOutboundConnections(),
	}

	startedAt := time.Now()
	application.outbound.claim(devices, startedAt)
	application.serveOutboundDevice(target)
	finishedAt := time.Now()

	tests := []struct {
		name string
		at   time.Time
		want []outboundTarget
	}{
		{name: "not dialed again one rescan later", at: finishedAt.Add(outboundRescanInterval), want: []outboundTarget{}},
		{name: "dialed again after the doubled pause", at: finishedAt.Add(2 * outboundRescanInterval), want: []outboundTarget{target}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := application.outbound.claim(devices, tt.at)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("claim() = %v, want %v", got, tt.want)
			}
		})
	}
}
