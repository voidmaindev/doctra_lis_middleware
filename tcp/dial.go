package tcp

import (
	"fmt"
	"net"
	"time"
)

// dialTimeout is how long one outbound connection attempt may take.
const dialTimeout = 5 * time.Second

// DialAndRead connects to a device that acts as a TCP server and reads its messages until the
// connection closes. The connection is registered under connString (the device's network address),
// the same key an accepted connection uses, so received data goes through the same pipeline.
// It returns an error only when the connection could not be opened.
func (t *TCP) DialAndRead(connString, address string) error {
	conn, err := net.DialTimeout("tcp", address, dialTimeout)
	if err != nil {
		return fmt.Errorf("failed to connect to %s: %w", address, err)
	}

	t.Log.Info("connected to " + connString)
	connData := newConnData(conn, connString)
	t.setConn(connData)

	t.ReadMessages(conn, connData)

	return nil
}
