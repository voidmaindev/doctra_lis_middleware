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

// stableConnectionAge is how long a connection has to last to count as accepted by the device.
// A connection that is closed sooner counts as rejected and makes the next pause longer.
const stableConnectionAge = 30 * time.Second

// maxReconnectDelay is the longest pause before a new connection attempt to one device.
const maxReconnectDelay = 5 * time.Minute

// outboundTarget is one device that acts as a TCP server and has to be connected to.
type outboundTarget struct {
	// connString is the device's network address, the key the message pipeline finds it by.
	connString string
	// address is the host:port to dial.
	address string
}

// outboundConnections tracks which outbound targets are being served, which ones are failing and
// when a target whose connection was closed may be dialed again.
type outboundConnections struct {
	mu     sync.Mutex
	active map[string]bool
	failed map[string]bool
	// rejections counts the connections in a row that the device closed right away.
	rejections map[string]int
	// retryAt is the earliest time of the next connection attempt.
	retryAt map[string]time.Time
}

// newOutboundConnections creates an empty outbound connection tracker.
func newOutboundConnections() *outboundConnections {
	return &outboundConnections{
		active:     map[string]bool{},
		failed:     map[string]bool{},
		rejections: map[string]int{},
		retryAt:    map[string]time.Time{},
	}
}

// claim returns the targets that are not served yet and may be dialed at the given time, and
// marks them as served.
func (o *outboundConnections) claim(devices []model.Device, now time.Time) []outboundTarget {
	o.mu.Lock()
	defer o.mu.Unlock()

	unavailable := map[string]bool{}
	for connString := range o.active {
		unavailable[connString] = true
	}
	for connString, retryAt := range o.retryAt {
		if now.Before(retryAt) {
			unavailable[connString] = true
		}
	}

	targets := outboundTargets(devices, unavailable)
	for _, target := range targets {
		o.active[target.connString] = true
	}

	return targets
}

// recordClose stores that a connection to the target ended after it lasted the given time and
// returns the pause before the next attempt. Some devices (the Mindray BC-30s) close a connection
// that is opened too soon after the previous one, so the pause grows while connections are
// rejected and starts over after a connection that lasted.
func (o *outboundConnections) recordClose(connString string, lasted time.Duration, now time.Time) time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()

	if lasted >= stableConnectionAge {
		o.rejections[connString] = 0
	} else {
		o.rejections[connString]++
	}

	delay := reconnectDelay(o.rejections[connString])
	o.retryAt[connString] = now.Add(delay)

	return delay
}

// reconnectDelay returns the pause before the next connection attempt after the given number of
// rejected connections in a row: the rescan interval, doubled per rejection, up to maxReconnectDelay.
func reconnectDelay(rejections int) time.Duration {
	delay := outboundRescanInterval
	for i := 0; i < rejections && delay < maxReconnectDelay; i++ {
		delay *= 2
	}

	if delay > maxReconnectDelay {
		return maxReconnectDelay
	}

	return delay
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
// in unavailable. Only the first device is used when several share a network address.
func outboundTargets(devices []model.Device, unavailable map[string]bool) []outboundTarget {
	targets := []outboundTarget{}
	seen := map[string]bool{}

	for _, device := range devices {
		host := strings.TrimSpace(device.NetAddress)
		port := strings.TrimSpace(device.NetPort)
		if host == "" || port == "" || unavailable[host] || seen[host] {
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

// connectMissingOutboundDevices dials every outbound device that has no connection being served
// and is not waiting for its next attempt.
func (a *DeviceServerApplication) connectMissingOutboundDevices() {
	devices, err := a.Store.DeviceStore.GetOutbound()
	if err != nil {
		a.Log.Err(err, "failed to get the outbound devices")
		return
	}

	for _, target := range a.outbound.claim(devices, time.Now()) {
		go a.serveOutboundDevice(target)
	}
}

// serveOutboundDevice connects to the device and reads from it until the connection closes.
// A device that cannot be reached is dialed again at the next rescan; after a connection that was
// opened and then closed, the next attempt waits for the pause recordClose returns.
func (a *DeviceServerApplication) serveOutboundDevice(target outboundTarget) {
	defer a.outbound.release(target.connString)

	startedAt := time.Now()
	err := a.TCP.DialAndRead(target.connString, target.address)
	if a.outbound.recordDial(target.connString, err != nil) {
		a.Log.Err(err, fmt.Sprintf("failed to connect to the device at %s, retrying every %s", target.address, outboundRescanInterval))
	}
	if err != nil {
		return
	}

	lasted := time.Since(startedAt)
	delay := a.outbound.recordClose(target.connString, lasted, time.Now())
	a.Log.Info(fmt.Sprintf("the connection to %s lasted %s, next attempt in %s", target.address, lasted.Round(time.Second), delay))
}
