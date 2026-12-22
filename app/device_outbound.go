package app

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/model"
)

// outboundRescanInterval is how often the outbound devices are reloaded and missing connections
// are dialed again. It is also the retry delay after a failed or dropped connection.
const outboundRescanInterval = 10 * time.Second

// outboundTarget is one device that acts as a TCP server and has to be connected to.
type outboundTarget struct {
	// connString is the device's network address, the key the message pipeline finds it by.
	connString string
	// address is the host:port to dial.
	address string
}

// outboundConnections tracks which outbound targets are being served and which ones are failing.
type outboundConnections struct {
	mu     sync.Mutex
	active map[string]bool
	failed map[string]bool
}

// newOutboundConnections creates an empty outbound connection tracker.
func newOutboundConnections() *outboundConnections {
	return &outboundConnections{
		active: map[string]bool{},
		failed: map[string]bool{},
	}
}

// claim returns the targets that are not served yet and marks them as served.
func (o *outboundConnections) claim(devices []model.Device) []outboundTarget {
	o.mu.Lock()
	defer o.mu.Unlock()

	targets := outboundTargets(devices, o.active)
	for _, target := range targets {
		o.active[target.connString] = true
	}

	return targets
}

// release marks the target as not served, so the next rescan dials it again.
func (o *outboundConnections) release(connString string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	delete(o.active, connString)
}

// recordDial stores the outcome of a connection attempt and reports whether it is the first
// failure since the last successful connection, so an unreachable device is logged once.
func (o *outboundConnections) recordDial(connString string, dialFailed bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	if !dialFailed {
		delete(o.failed, connString)
		return false
	}

	alreadyFailed := o.failed[connString]
	o.failed[connString] = true

	return !alreadyFailed
}

// outboundTargets returns the devices to dial: those with a network address and port that are not
// in active. Only the first device is used when several share a network address.
func outboundTargets(devices []model.Device, active map[string]bool) []outboundTarget {
	targets := []outboundTarget{}
	seen := map[string]bool{}

	for _, device := range devices {
		host := strings.TrimSpace(device.NetAddress)
		port := strings.TrimSpace(device.NetPort)
		if host == "" || port == "" || active[host] || seen[host] {
			continue
		}

		seen[host] = true
		targets = append(targets, outboundTarget{
			connString: host,
			address:    net.JoinHostPort(host, port),
		})
	}

	return targets
}

// ConnectOutboundDevices keeps a connection open to every device that acts as a TCP server
// (devices with a network port). It runs until the device server is stopped.
func (a *DeviceServerApplication) ConnectOutboundDevices() {
	ticker := time.NewTicker(outboundRescanInterval)
	defer ticker.Stop()

	for {
		a.connectMissingOutboundDevices()

		select {
		case <-a.stopOutbound:
			return
		case <-ticker.C:
		}
	}
}

// connectMissingOutboundDevices dials every outbound device that has no connection being served.
func (a *DeviceServerApplication) connectMissingOutboundDevices() {
	devices, err := a.Store.DeviceStore.GetOutbound()
	if err != nil {
		a.Log.Err(err, "failed to get the outbound devices")
		return
	}

	for _, target := range a.outbound.claim(devices) {
		go a.serveOutboundDevice(target)
	}
}

// serveOutboundDevice connects to the device and reads from it until the connection closes.
func (a *DeviceServerApplication) serveOutboundDevice(target outboundTarget) {
	defer a.outbound.release(target.connString)

	err := a.TCP.DialAndRead(target.connString, target.address)
	if a.outbound.recordDial(target.connString, err != nil) {
		a.Log.Err(err, fmt.Sprintf("failed to connect to the device at %s, retrying every %s", target.address, outboundRescanInterval))
	}
}
