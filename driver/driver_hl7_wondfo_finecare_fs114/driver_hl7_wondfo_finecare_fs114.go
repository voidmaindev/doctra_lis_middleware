// Package driver_hl7_wondfo_finecare_fs114 is the driver for the Wondfo Finecare FIA Meter II Plus SE (FS-114).
//
// The meter uploads results as HL7 2.4 ORU^R01 messages over MLLP, but with a text OBX-1 and
// without a sample ID in the fields the generic hl7_231 driver reads. It also re-sends every
// result until it receives an HL7 ACK. See docs/devices-medhouse.md.
package driver_hl7_wondfo_finecare_fs114

import (
	"net"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
)

const (
	rawDataStartString = "\x0b" // VT, MLLP start block
	rawDataEndString   = "\x1c" // FS, MLLP end block

	// ackDataKey is the key of the HL7 ACK message in the additional data of Unmarshal.
	ackDataKey = "ACK"
)

// Driver_hl7_wondfo_finecare_fs114 is the driver for the "Wondfo Finecare FS-114" laboratory device data format.
type Driver_hl7_wondfo_finecare_fs114 struct {
	log                *log.Logger
	store              *store.Store
	deviceQueryService *services.DeviceQueryService
}

// NewDriver creates a new "Wondfo Finecare FS-114" driver.
func NewDriver(logger *log.Logger, store *store.Store, deviceQueryService *services.DeviceQueryService) *Driver_hl7_wondfo_finecare_fs114 {
	return &Driver_hl7_wondfo_finecare_fs114{
		log:                logger,
		store:              store,
		deviceQueryService: deviceQueryService,
	}
}

// Log returns the logger.
func (d *Driver_hl7_wondfo_finecare_fs114) Log() *log.Logger {
	return d.log
}

// Store returns the store.
func (d *Driver_hl7_wondfo_finecare_fs114) Store() *store.Store {
	return d.store
}

// RawDataStartString returns the start string of the raw data.
func (d *Driver_hl7_wondfo_finecare_fs114) RawDataStartString() string {
	return rawDataStartString
}

// RawDataEndString returns the end string of the raw data.
func (d *Driver_hl7_wondfo_finecare_fs114) RawDataEndString() string {
	return rawDataEndString
}

// DataToBeReplaced returns the data to be replaced.
func (d *Driver_hl7_wondfo_finecare_fs114) DataToBeReplaced() map[string]string {
	return map[string]string{}
}

// SendSimpleACK sends an ACK message.
// The meter expects an HL7 ACK message instead, which is sent by PostUnmarshalActions.
func (d *Driver_hl7_wondfo_finecare_fs114) SendSimpleACK(conn net.Conn) error {
	return nil
}

// ReceivedSimpleACK checks if the message is a simple ACK message.
func (d *Driver_hl7_wondfo_finecare_fs114) ReceivedSimpleACK(msg string) bool {
	return false
}

// PostUnmarshalActions sends the HL7 ACK of the message to the meter.
// It is called once per stored lab data with the same additional data, so the ACK is removed
// from the data after it was sent: a message with several results is acknowledged once.
func (d *Driver_hl7_wondfo_finecare_fs114) PostUnmarshalActions(conn net.Conn, data map[string]interface{}) error {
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
