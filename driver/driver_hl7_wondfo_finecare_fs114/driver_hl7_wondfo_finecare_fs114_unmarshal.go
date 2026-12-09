package driver_hl7_wondfo_finecare_fs114

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/model"
)

const (
	cr = "\x0D"
	lf = "\x0A"

	fieldSeparator     = "|"
	componentSeparator = "^"

	segmentHeader  = "MSH"
	segmentPatient = "PID"
	segmentOrder   = "OBR"
	segmentResult  = "OBX"

	// Positions after splitting a segment on "|". In MSH the field separator is MSH-1 itself,
	// so MSH-n is at position n-1; in every other segment field n is at position n.
	headerEncodingCharsField = 1  // MSH-2
	headerSendingAppField    = 2  // MSH-3
	headerSendingFacField    = 3  // MSH-4
	headerControlIDField     = 9  // MSH-10
	headerProcessingIDField  = 10 // MSH-11
	headerVersionField       = 11 // MSH-12
	headerAckTypeField       = 15 // MSH-16
	headerCountryField       = 16 // MSH-17
	headerCharsetField       = 17 // MSH-18

	patientIDField   = 3 // PID-3, empty ("^^") unless the operator enters a patient ID
	patientNameField = 5 // PID-5, the name field as typed on the meter

	orderTestNumberField    = 3 // OBR-3, running test number of the meter
	orderCompletedDateField = 7 // OBR-7

	resultItemCodeField      = 3  // OBX-3
	resultItemNameField      = 4  // OBX-4
	resultValueField         = 5  // OBX-5
	resultUnitField          = 6  // OBX-6
	resultCompletedDateField = 14 // OBX-14

	dateTimeLayout = "20060102150405"

	ackSendingApplication = "LIS"
	ackMessageType        = "ACK^R01"
	ackCodeAccept         = "AA"
	ackText               = "Message accepted"
	ackErrorCodeNone      = "0"
	segmentAcknowledgment = "MSA"
)

var (
	errNoControlID     = errors.New("message without a control ID in the MSH segment")
	errNoBarcode       = errors.New("result without a patient ID, a name or a test number")
	errUnmarshalFailed = errors.New("failed to unmarshal raw data")
)

// Unmarshal unmarshals the raw data (one HL7 message without the MLLP framing) to the lab data.
// The additional data carries the HL7 ACK that PostUnmarshalActions sends back.
func (d *Driver_hl7_wondfo_finecare_fs114) Unmarshal(rawData string) (labDatas []*model.LabData, additionalData map[string]interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("unknown error occurred while unmarshalling raw data: " + fmt.Sprint(r))
			labDatas = []*model.LabData{}
			additionalData = nil
			err = errUnmarshalFailed
		}
	}()

	segments := splitSegments(rawData)

	ackMsg, err := buildACK(findSegment(segments, segmentHeader), time.Now())
	if err != nil {
		d.log.Err(err, "failed to build the HL7 ACK message")
		return nil, nil, err
	}

	labDatas, err = messageLabDatas(segments)
	if err != nil {
		d.log.Err(err, "failed to parse the HL7 message")
		return nil, nil, err
	}

	return labDatas, map[string]interface{}{ackDataKey: ackMsg}, nil
}

// splitSegments splits the message into segments and each segment into fields.
func splitSegments(rawData string) [][]string {
	segments := [][]string{}

	for _, segment := range strings.Split(strings.ReplaceAll(rawData, lf, cr), cr) {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}

		segments = append(segments, strings.Split(segment, fieldSeparator))
	}

	return segments
}

// findSegment returns the fields of the first segment with the name, or nil when there is none.
func findSegment(segments [][]string, name string) []string {
	for _, fields := range segments {
		if fields[0] == name {
			return fields
		}
	}

	return nil
}

// messageLabDatas converts the OBX segments of a message to lab datas.
// A message without results gives no lab data and no error; it is still acknowledged.
func messageLabDatas(segments [][]string) ([]*model.LabData, error) {
	var patient, order []string
	var labDatas []*model.LabData

	for _, fields := range segments {
		switch fields[0] {
		case segmentPatient:
			patient = fields
		case segmentOrder:
			order = fields
		case segmentResult:
			labData, err := resultLabData(fields, patient, order)
			if err != nil {
				return nil, err
			}
			if labData == nil {
				continue
			}

			labData.Index = uint(len(labDatas) + 1)
			labDatas = append(labDatas, labData)
		}
	}

	return labDatas, nil
}

// resultLabData converts an OBX segment to a lab data. It returns nil for a result without an item or a value.
func resultLabData(result []string, patient []string, order []string) (*model.LabData, error) {
	param := firstNonEmpty(fieldAt(result, resultItemNameField), fieldAt(result, resultItemCodeField))
	value := strings.TrimSpace(fieldAt(result, resultValueField))
	if param == "" || value == "" {
		return nil, nil
	}

	barcode := messageBarcode(patient, order)
	if barcode == "" {
		return nil, errNoBarcode
	}

	completedDateValue := firstNonEmpty(fieldAt(result, resultCompletedDateField), fieldAt(order, orderCompletedDateField))
	completedDate, err := time.Parse(dateTimeLayout, completedDateValue)
	if err != nil {
		return nil, fmt.Errorf("failed to get completed date from %q: %w", completedDateValue, err)
	}

	return &model.LabData{
		Barcode:       barcode,
		Param:         param,
		Result:        value,
		Unit:          strings.TrimSpace(fieldAt(result, resultUnitField)),
		CompletedDate: completedDate,
	}, nil
}

// messageBarcode gets the sample identifier: the patient ID when the operator entered one,
// otherwise the text typed in the name field, otherwise the running test number of the meter.
func messageBarcode(patient []string, order []string) string {
	patientID := firstNonEmpty(strings.Split(fieldAt(patient, patientIDField), componentSeparator)...)

	return firstNonEmpty(patientID, fieldAt(patient, patientNameField), fieldAt(order, orderTestNumberField))
}

// buildACK builds the HL7 ACK (MSH + MSA, MLLP framed) that accepts the message with the header.
func buildACK(header []string, now time.Time) (string, error) {
	controlID := strings.TrimSpace(fieldAt(header, headerControlIDField))
	if controlID == "" {
		return "", errNoControlID
	}

	ackHeader := []string{
		segmentHeader,
		fieldAt(header, headerEncodingCharsField),
		ackSendingApplication,
		"",
		fieldAt(header, headerSendingAppField),
		fieldAt(header, headerSendingFacField),
		now.Format(dateTimeLayout),
		"",
		ackMessageType,
		controlID,
		fieldAt(header, headerProcessingIDField),
		fieldAt(header, headerVersionField),
		"", "", "",
		fieldAt(header, headerAckTypeField),
		fieldAt(header, headerCountryField),
		fieldAt(header, headerCharsetField),
	}
	acknowledgment := []string{segmentAcknowledgment, ackCodeAccept, controlID, ackText, "", "", ackErrorCodeNone, ""}

	return rawDataStartString +
		strings.Join(ackHeader, fieldSeparator) + cr +
		strings.Join(acknowledgment, fieldSeparator) + cr +
		rawDataEndString + cr, nil
}

// firstNonEmpty returns the first value that is not blank, trimmed, or an empty string.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}

	return ""
}

// fieldAt returns the field at the index, or an empty string when the segment is shorter.
func fieldAt(fields []string, index int) string {
	if index < len(fields) {
		return fields[index]
	}

	return ""
}
