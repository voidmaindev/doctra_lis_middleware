package driver_hl7_mindray_bc30s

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

	segmentHeader         = "MSH"
	segmentOrder          = "OBR"
	segmentResult         = "OBX"
	segmentAcknowledgment = "MSA"

	// Positions after splitting a segment on "|". In MSH the field separator is MSH-1 itself,
	// so MSH-n is at position n-1; in every other segment field n is at position n.
	headerEncodingCharsField = 1  // MSH-2
	headerMessageTypeField   = 8  // MSH-9
	headerControlIDField     = 9  // MSH-10
	headerProcessingIDField  = 10 // MSH-11
	headerVersionField       = 11 // MSH-12
	headerCharsetField       = 17 // MSH-18

	orderSampleIDField      = 3 // OBR-3, sample ID (QC file number in QC messages)
	orderCompletedDateField = 7 // OBR-7, time of analysis

	resultValueTypeField  = 2 // OBX-2
	resultIdentifierField = 3 // OBX-3, "ID^Name^EncodeSys"
	resultValueField      = 5 // OBX-5
	resultUnitField       = 6 // OBX-6

	// Components of OBX-3.
	identifierCodeComponent   = 0
	identifierNameComponent   = 1
	identifierSystemComponent = 2

	messageTypeResults = "ORU" // analysis results and QC data; everything else is ignored
	processingIDQC     = "Q"   // MSH-11 of a QC message
	valueTypeNumeric   = "NM"  // OBX-2 of a measured parameter

	// OBX lines with a numeric value that are not analysis results.
	ageIdentifierCode   = "30525-0" // patient age
	mindrayCodingSystem = "99MRC"   // Mindray's own item codes
	histogramCodePrefix = "15"      // 99MRC 15xxx: histogram lines, lengths and totals
	researchUseMarker   = "*"       // prefix of research-use-only parameters (*ALY#, *LIC#)

	dateTimeLayout = "20060102150405"

	defaultEncodingChars  = `^~\&`
	defaultVersion        = "2.3.1"
	defaultCharset        = "UNICODE"
	ackSendingApplication = "LIS"
	ackMessageType        = "ACK^R01"
	ackCodeAccept         = "AA"
)

var (
	errNoHeader        = errors.New("message without an MSH segment")
	errNoControlID     = errors.New("message without a control ID in the MSH segment")
	errNoSampleID      = errors.New("result without a sample ID in the OBR segment")
	errUnmarshalFailed = errors.New("failed to unmarshal raw data")
)

// Unmarshal unmarshals the raw data (one HL7 message without the MLLP framing) to the lab data.
// The additional data carries the HL7 ACK that PostUnmarshalActions sends back.
//
// A QC message is acknowledged but gives no lab data. A message that is not ORU (for example a
// work-list query ORM^O01) is ignored without an answer.
func (d *Driver_hl7_mindray_bc30s) Unmarshal(rawData string) (labDatas []*model.LabData, additionalData map[string]interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("unknown error occurred while unmarshalling raw data: " + fmt.Sprint(r))
			labDatas = []*model.LabData{}
			additionalData = nil
			err = errUnmarshalFailed
		}
	}()

	segments := splitSegments(rawData)

	header := findSegment(segments, segmentHeader)
	if header == nil {
		d.log.Err(errNoHeader, "failed to parse the HL7 message")
		return nil, nil, errNoHeader
	}

	if messageType(header) != messageTypeResults {
		d.log.Info("ignored an HL7 message of type " + fieldAt(header, headerMessageTypeField))
		return nil, nil, nil
	}

	ackMsg, err := buildACK(header, time.Now())
	if err != nil {
		d.log.Err(err, "failed to build the HL7 ACK message")
		return nil, nil, err
	}
	additionalData = map[string]interface{}{ackDataKey: ackMsg}

	if strings.TrimSpace(fieldAt(header, headerProcessingIDField)) == processingIDQC {
		return nil, additionalData, nil
	}

	labDatas, err = messageLabDatas(segments)
	if err != nil {
		d.log.Err(err, "failed to parse the HL7 message")
		return nil, nil, err
	}

	return labDatas, additionalData, nil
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

// messageType returns the message type of the header without the event, e.g. "ORU" for "ORU^R01".
func messageType(header []string) string {
	return componentAt(fieldAt(header, headerMessageTypeField), 0)
}

// messageLabDatas converts the OBX segments of a message to lab datas.
// A message without analysis results gives no lab data and no error; it is still acknowledged.
func messageLabDatas(segments [][]string) ([]*model.LabData, error) {
	var order []string
	var labDatas []*model.LabData

	for _, fields := range segments {
		switch fields[0] {
		case segmentOrder:
			order = fields
		case segmentResult:
			labData, err := resultLabData(fields, order)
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

// resultLabData converts an OBX segment to a lab data.
// It returns nil for a line that is not an analysis result or has no value.
func resultLabData(result []string, order []string) (*model.LabData, error) {
	if !isAnalysisResult(result) {
		return nil, nil
	}

	identifier := fieldAt(result, resultIdentifierField)
	param := firstNonEmpty(
		strings.TrimPrefix(componentAt(identifier, identifierNameComponent), researchUseMarker),
		componentAt(identifier, identifierCodeComponent),
	)
	value := strings.TrimSpace(fieldAt(result, resultValueField))
	if param == "" || value == "" {
		return nil, nil
	}

	barcode := strings.TrimSpace(fieldAt(order, orderSampleIDField))
	if barcode == "" {
		return nil, errNoSampleID
	}

	completedDateValue := strings.TrimSpace(fieldAt(order, orderCompletedDateField))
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

// isAnalysisResult reports whether the OBX segment carries a measured parameter. Sample
// attributes (take mode, blood mode, reference group, remark) are not numeric; the age and the
// histogram metadata are numeric but are not results.
func isAnalysisResult(result []string) bool {
	if strings.TrimSpace(fieldAt(result, resultValueTypeField)) != valueTypeNumeric {
		return false
	}

	identifier := fieldAt(result, resultIdentifierField)
	code := componentAt(identifier, identifierCodeComponent)
	if code == ageIdentifierCode {
		return false
	}

	isMindrayCode := componentAt(identifier, identifierSystemComponent) == mindrayCodingSystem

	return !(isMindrayCode && strings.HasPrefix(code, histogramCodePrefix))
}

// buildACK builds the HL7 ACK (MSH + MSA, MLLP framed) that accepts the message with the header.
// The processing ID is the one of the received message: "P" for samples, "Q" for QC.
func buildACK(header []string, now time.Time) (string, error) {
	controlID := strings.TrimSpace(fieldAt(header, headerControlIDField))
	if controlID == "" {
		return "", errNoControlID
	}

	ackHeader := []string{
		segmentHeader,
		firstNonEmpty(fieldAt(header, headerEncodingCharsField), defaultEncodingChars),
		ackSendingApplication,
		"", "", "",
		now.Format(dateTimeLayout),
		"",
		ackMessageType,
		controlID,
		strings.TrimSpace(fieldAt(header, headerProcessingIDField)),
		firstNonEmpty(fieldAt(header, headerVersionField), defaultVersion),
		"", "", "", "", "",
		firstNonEmpty(fieldAt(header, headerCharsetField), defaultCharset),
	}
	acknowledgment := []string{segmentAcknowledgment, ackCodeAccept, controlID}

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

// componentAt returns the trimmed component of the field at the index, or an empty string.
func componentAt(field string, index int) string {
	return strings.TrimSpace(fieldAt(strings.Split(field, componentSeparator), index))
}
