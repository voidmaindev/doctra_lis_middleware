// Package driver_text_coatron_m1 is the driver for the TECO Coatron M1 coagulometer.
//
// The analyzer has a one-way RS-232 port (reached through a serial-to-Ethernet converter) and
// sends the same plain text it would send to a printer. See docs/devices-medhouse.md.
package driver_text_coatron_m1

import (
	"net"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
)

const (
	// The output has no start marker: a result block begins with the first character received.
	rawDataStartString = ""
	// A result block is followed by empty lines.
	rawDataEndString = "\n\n"
)

// Driver_text_coatron_m1 is the driver for the "TECO Coatron M1" laboratory device data format.
type Driver_text_coatron_m1 struct {
	log                *log.Logger
	store              *store.Store
	deviceQueryService *services.DeviceQueryService
}

// NewDriver creates a new "TECO Coatron M1" driver.
func NewDriver(logger *log.Logger, store *store.Store, deviceQueryService *services.DeviceQueryService) *Driver_text_coatron_m1 {
	return &Driver_text_coatron_m1{
		log:                logger,
		store:              store,
		deviceQueryService: deviceQueryService,
	}
}

// Log returns the logger.
func (d *Driver_text_coatron_m1) Log() *log.Logger {
	return d.log
}

// Store returns the store.
func (d *Driver_text_coatron_m1) Store() *store.Store {
	return d.store
}

// RawDataStartString returns the start string of the raw data.
func (d *Driver_text_coatron_m1) RawDataStartString() string {
	return rawDataStartString
}

// RawDataEndString returns the end string of the raw data.
func (d *Driver_text_coatron_m1) RawDataEndString() string {
	return rawDataEndString
}

// DataToBeReplaced returns the data to be replaced.
func (d *Driver_text_coatron_m1) DataToBeReplaced() map[string]string {
	return map[string]string{}
}

// SendSimpleACK sends an ACK message.
// The serial port of the analyzer is one-way, so nothing is sent back.
func (d *Driver_text_coatron_m1) SendSimpleACK(conn net.Conn) error {
	return nil
}

// ReceivedSimpleACK checks if the message is a simple ACK message.
func (d *Driver_text_coatron_m1) ReceivedSimpleACK(msg string) bool {
	return false
}

// PostUnmarshalActions performs the post-unmarshal actions.
func (d *Driver_text_coatron_m1) PostUnmarshalActions(conn net.Conn, data map[string]interface{}) error {
	return nil
}
