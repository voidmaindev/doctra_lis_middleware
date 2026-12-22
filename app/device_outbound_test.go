package app

import (
	"reflect"
	"testing"

	"github.com/voidmaindev/doctra_lis_middleware/model"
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

	connections := newOutboundConnections()
	for _, step := range steps {
		if step.release {
			connections.release(testAnalyzerAddress)
		}
		got := connections.claim(devices)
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
