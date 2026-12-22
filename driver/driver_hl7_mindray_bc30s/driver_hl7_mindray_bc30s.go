// Package driver_hl7_mindray_bc30s is the driver for the Mindray BC-30s (and BC-20s) auto hematology analyzer.
//
// The analyzer is the TCP server of the link: the device server connects to it (device with a
// net_port). It then sends a heartbeat byte every 3 seconds and uploads results as HL7 2.3.1
// ORU^R01 messages over MLLP, each answered with an ACK^R01. See docs/devices-medhouse.md.
package driver_hl7_mindray_bc30s

import (
	"net"
	"strings"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
)

const (
	rawDataStartString = "\x0b" // VT, MLLP start block
	rawDataEndString   = "\x1c" // FS, MLLP end block

	// heartbeat is the control code the analyzer sends every 3 seconds on an open connection.
	// It never appears inside the HL7 text, so it is removed from everything that is received.
	heartbeat = "\x02"

	// ackDataKey is the key of the HL7 ACK message in the additional data of Unmarshal.
	ackDataKey = "ACK"
)

// Driver_hl7_mindray_bc30s is the driver for the "Mindray BC-30s" laboratory device data format.
type Driver_hl7_mindray_bc30s struct {
	log                *log.Logger
	store              *store.Store
	deviceQueryService *services.DeviceQueryService
}

// NewDriver creates a new "Mindray BC-30s" driver.
func NewDriver(logger *log.Logger, store *store.Store, deviceQueryService *services.DeviceQueryService) *Driver_hl7_mindray_bc30s {
	return &Driver_hl7_mindray_bc30s{
		log:                logger,
		store:              store,
		deviceQueryService: deviceQueryService,
	}
}

// Log returns the logger.
func (d *Driver_hl7_mindray_bc30s) Log() *log.Logger {
	return d.log
}

// Store returns the store.
func (d *Driver_hl7_mindray_bc30s) Store() *store.Store {
	return d.store
}

// RawDataStartString returns the start string of the raw data.
func (d *Driver_hl7_mindray_bc30s) RawDataStartString() string {
	return rawDataStartString
}

// RawDataEndString returns the end string of the raw data.
func (d *Driver_hl7_mindray_bc30s) RawDataEndString() string {
	return rawDataEndString
}

// DataToBeReplaced returns the data to be replaced: the heartbeat byte is dropped.
func (d *Driver_hl7_mindray_bc30s) DataToBeReplaced() map[string]string {
	return map[string]string{heartbeat: ""}
}

// IsKeepAlive reports whether the read is nothing but heartbeat bytes. The device server does
// not log such a read; without this the log would grow by two lines every 3 seconds.
func (d *Driver_hl7_mindray_bc30s) IsKeepAlive(msg string) bool {
	return msg != "" && strings.Trim(msg, heartbeat) == ""
}

// SendSimpleACK sends an ACK message.
// The analyzer expects an HL7 ACK message instead, which is sent by PostUnmarshalActions.
func (d *Driver_hl7_mindray_bc30s) SendSimpleACK(conn net.Conn) error {
	return nil
}

// ReceivedSimpleACK checks if the message is a simple ACK message.
func (d *Driver_hl7_mindray_bc30s) ReceivedSimpleACK(msg string) bool {
	return false
}

// PostUnmarshalActions sends the HL7 ACK of the message to the analyzer.
// It is called once per stored lab data with the same additional data, so the ACK is removed
// from the data after it was sent: a message with many results is acknowledged once.
func (d *Driver_hl7_mindray_bc30s) PostUnmarshalActions(conn net.Conn, data map[string]interface{}) error {
	ackMsg, ok := data[ackDataKey].(string)
	if !ok {
		return nil
	}

	_, err := conn.Write([]byte(ackMsg))
	if err != nil {
		d.log.Err(err, "failed to send the HL7 ACK message")
		return err
	}

	delete(data, ackDataKey)

	return nil
}
