// Package driver provides the interface for the driver of the laboratory device.
package driver

import (
	"fmt"
	"net"
	"strings"

	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_astm"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_astm_e1394_97"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_astm_erba_ec90"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_astm_wondfo_accre_8"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_hl7_231"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_hl7_mindray_bc30s"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_hl7_wondfo_finecare_fs114"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_text_coatron_m1"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_text_combilyzer_13_Human"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_text_dri_chem_nx600"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_text_huma_reader_hs"
	"github.com/voidmaindev/doctra_lis_middleware/driver/driver_text_humalyzer_primus_human"
	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/model"
	"github.com/voidmaindev/doctra_lis_middleware/services"
	"github.com/voidmaindev/doctra_lis_middleware/store"
	"github.com/voidmaindev/doctra_lis_middleware/tcp"
)

// Driver is the interface for the driver of the laboratory device.
type Driver interface {
	Log() *log.Logger
	Store() *store.Store
	RawDataStartString() string
	RawDataEndString() string
	DataToBeReplaced() map[string]string
	Unmarshal(string) ([]*model.LabData, map[string]interface{}, error)
	SendSimpleACK(net.Conn) error
	ReceivedSimpleACK(msg string) bool
	PostUnmarshalActions(net.Conn, map[string]interface{}) error
}

// KeepAliveDetector is implemented by drivers of devices that send keep-alive data on an idle
// connection (for example the heartbeat byte of the Mindray BC-30s). It is optional.
type KeepAliveDetector interface {
	// IsKeepAlive reports whether a read, as received, is nothing but keep-alive data.
	IsKeepAlive(msg string) bool
}

// IsKeepAlive reports whether the read is nothing but keep-alive data of the driver's device.
// Such a read carries no information and is not logged by the device server.
func IsKeepAlive(d Driver, msg string) bool {
	detector, ok := d.(KeepAliveDetector)

	return ok && detector.IsKeepAlive(msg)
}

// NewDriver creates a new driver.
func NewDriver(driverName string, logger *log.Logger, store *store.Store, deviceQueryService *services.DeviceQueryService) (Driver, error) {
	normalizedDriverName := normalizeDriverName(driverName)

	switch normalizedDriverName {
	case "hl7231":
		return driver_hl7_231.NewDriver(logger, store, deviceQueryService), nil
	case "astm":
		return driver_astm.NewDriver(logger, store, deviceQueryService), nil
	case "astme139497":
		return driver_astm_e1394_97.NewDriver(logger, store, deviceQueryService), nil
	case "astmwondfoaccre8":
		return driver_astm_wondfo_accre_8.NewDriver(logger, store, deviceQueryService), nil
	case "textcombilyzer13human":
		return driver_text_combilyzer_13_Human.NewDriver(logger, store, deviceQueryService), nil
	case "texthumalyzerprimushuman":
		return driver_text_humalyzer_primus_human.NewDriver(logger, store, deviceQueryService), nil
	case "texthumareaderhs":
		return driver_text_huma_reader_hs.NewDriver(logger, store, deviceQueryService), nil
	case "textdrichemnx600":
		return driver_text_dri_chem_nx600.NewDriver(logger, store, deviceQueryService), nil
	case "textcoatronm1":
		return driver_text_coatron_m1.NewDriver(logger, store, deviceQueryService), nil
	case "astmerbaec90":
		return driver_astm_erba_ec90.NewDriver(logger, store, deviceQueryService), nil
	case "hl7wondfofinecarefs114":
		return driver_hl7_wondfo_finecare_fs114.NewDriver(logger, store, deviceQueryService), nil
	case "hl7mindraybc30s":
		return driver_hl7_mindray_bc30s.NewDriver(logger, store, deviceQueryService), nil
	}

	return nil, fmt.Errorf("unknown driver: %s", driverName)
}

// normalizeDriverName normalizes the driver name.
func normalizeDriverName(driverName string) string {
	rv := driverName
	rv = strings.Trim(rv, " ")
	rv = strings.ToLower(rv)

	deletions := []string{".", " ", "_", "-"}
	for _, deletion := range deletions {
		rv = strings.ReplaceAll(rv, deletion, "")
	}

	return rv
}

func Drivers() []string {
	return []string{
		"hl7_231",
		"astm",
		"astm_E1394-97",
		"astm_wondfo_accre_8",
		"text_combilyzer_13_human",
		"text_humalyzer_primus_human",
		"text_huma_reader_hs",
		"text_dri_chem_nx600",
		"text_coatron_m1",
		"astm_erba_ec90",
		"hl7_wondfo_finecare_fs114",
		"hl7_mindray_bc30s",
	}
}

// GetRawDatas gets the raw datas from the message.
func GetRawDatas(d Driver, msg string, prds *tcp.PrevData) []string {
	rawDatas := []string{}

	rawDataStartString := d.RawDataStartString()
	rawDataEndString := d.RawDataEndString()

	for len(msg) > 0 {
		if !prds.Started {
			startIndex := strings.Index(msg, d.RawDataStartString())
			if startIndex == -1 {
				break
			}
			prds.Started = true
			msg = msg[startIndex+len(rawDataStartString):]
		} else {
			endIndex := strings.Index(msg, d.RawDataEndString())
			if endIndex == -1 {
				prds.Data += msg
				break
			}
			rawData := prds.Data + msg[:endIndex]
			if len(rawData) > 0 {
				rawDatas = append(rawDatas, rawData)
			}
			msg = msg[endIndex+len(rawDataEndString):]
			prds.Data = ""
			prds.Started = false
		}
	}

	return rawDatas
}
