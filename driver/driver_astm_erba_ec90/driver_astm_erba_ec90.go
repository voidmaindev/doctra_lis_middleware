// Package driver_astm_erba_ec90 is the driver for the Erba Mannheim EC90 electrolyte analyzer.
//
// The analyzer uploads results in ASTM E1381 frames, but the records inside are not ASTM E1394:
// results come as "OBX" records (after "P" and "OBR") instead of "O" and "R" records, so the
// generic ASTM drivers cannot parse it. See docs/devices-medhouse.md.
package driver_astm_erba_ec90

import (
	"net"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
)

const (
	rawDataStartString = "\x05" // ENQ
	rawDataEndString   = "\x04" // EOT
	ack                = 0x06
)

// Driver_astm_erba_ec90 is the driver for the "Erba Mannheim EC90" laboratory device data format.
type Driver_astm_erba_ec90 struct {
	log                *log.Logger
	store              *store.Store
	deviceQueryService *services.DeviceQueryService
}

// NewDriver creates a new "Erba Mannheim EC90" driver.
func NewDriver(logger *log.Logger, store *store.Store, deviceQueryService *services.DeviceQueryService) *Driver_astm_erba_ec90 {
	return &Driver_astm_erba_ec90{
		log:                logger,
		store:              store,
		deviceQueryService: deviceQueryService,
	}
}

// Log returns the logger.
func (d *Driver_astm_erba_ec90) Log() *log.Logger {
	return d.log
}

// Store returns the store.
func (d *Driver_astm_erba_ec90) Store() *store.Store {
	return d.store
}

// RawDataStartString returns the start string of the raw data.
func (d *Driver_astm_erba_ec90) RawDataStartString() string {
	return rawDataStartString
}

// RawDataEndString returns the end string of the raw data.
func (d *Driver_astm_erba_ec90) RawDataEndString() string {
	return rawDataEndString
}

// DataToBeReplaced returns the data to be replaced.
func (d *Driver_astm_erba_ec90) DataToBeReplaced() map[string]string {
	return map[string]string{}
}

// SendSimpleACK sends an ACK message.
// The analyzer sends one frame at a time and waits for an ACK before the next one.
func (d *Driver_astm_erba_ec90) SendSimpleACK(conn net.Conn) error {
	_, err := conn.Write([]byte{ack})
	if err != nil {
		return err
	}

	return nil
}

// ReceivedSimpleACK checks if the message is an ACK message.
func (d *Driver_astm_erba_ec90) ReceivedSimpleACK(msg string) bool {
	return msg == string(rune(ack))
}

// PostUnmarshalActions performs the post-unmarshal actions.
// The EC90 only uploads results (no host query), so there is nothing to do.
func (d *Driver_astm_erba_ec90) PostUnmarshalActions(conn net.Conn, data map[string]interface{}) error {
	return nil
}
