package driver_astm_erba_ec90

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/model"
)

const (
	enq = "\x05"
	stx = "\x02"
	etb = "\x17"
	etx = "\x03"
	cr  = "\x0D"
	lf  = "\x0A"

	fieldSeparator    = "|"
	frameNumberDigits = "01234567"

	recordTypePatient = "P"
	recordTypeResult  = "OBX"

	// Patient record: P|seq|<sample number>|...
	patientSampleNumberField = 2

	// Result record: OBX|seq|<sample number>|TYPE|<analyte>|<value>|<unit>|<flag>||||<completed date>|
	resultSampleNumberField  = 2
	resultAnalyteField       = 4
	resultValueField         = 5
	resultUnitField          = 6
	resultCompletedDateField = 11

	completedDateLayout            = "200601021504"
	completedDateLayoutWithSeconds = "20060102150405"
)

var (
	errNoSampleNumber  = errors.New("result record without a sample number")
	errUnmarshalFailed = errors.New("failed to unmarshal raw data")
)

// Unmarshal unmarshals the raw data (everything between ENQ and EOT) to the lab data.
func (d *Driver_astm_erba_ec90) Unmarshal(rawData string) (labDatas []*model.LabData, additionalData map[string]interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("unknown error occurred while unmarshalling raw data: " + fmt.Sprint(r))
			labDatas = []*model.LabData{}
			err = errUnmarshalFailed
		}
	}()

	patientSampleNumber := ""
	index := uint(0)

	for _, record := range splitRecords(rawData) {
		fields := strings.Split(record, fieldSeparator)

		switch fields[0] {
		case recordTypePatient:
			patientSampleNumber = strings.TrimSpace(fieldAt(fields, patientSampleNumberField))
			index = 0
		case recordTypeResult:
			labData, err := resultLabData(fields, patientSampleNumber)
			if err != nil {
				d.log.Err(err, "failed to parse the result record: "+record)
				return labDatas, nil, err
			}
			if labData == nil {
				continue
			}

			index++
			labData.Index = index
			labDatas = append(labDatas, labData)
		}
	}

	return labDatas, additionalData, nil
}

// splitRecords splits the raw data into records (H, P, OBR, OBX, L) without framing.
// Intermediate frames (ended by ETB) are joined with the frame that follows them.
// An ENQ repeated by the analyzer ends up inside the raw data and is dropped.
// Checksums are ignored: the header frame is sent without STX and frame number.
func splitRecords(rawData string) []string {
	records := []string{}
	pending := ""

	for _, frame := range strings.Split(strings.ReplaceAll(rawData, enq, ""), stx) {
		content, isIntermediate := frameContent(frame)
		pending += content
		if isIntermediate {
			continue
		}

		if pending != "" {
			records = append(records, pending)
		}
		pending = ""
	}

	return records
}

// frameContent returns the record text of a frame and whether the frame is an intermediate one.
func frameContent(frame string) (string, bool) {
	end := strings.IndexAny(frame, etb+etx)
	isIntermediate := end != -1 && frame[end:end+1] == etb
	if end == -1 {
		end = len(frame)
	}

	content := strings.Trim(frame[:end], cr+lf)
	if content != "" && strings.Contains(frameNumberDigits, content[:1]) {
		content = content[1:]
	}

	return content, isIntermediate
}

// resultLabData converts a result record to a lab data. It returns nil for a record without an analyte or a value.
func resultLabData(fields []string, patientSampleNumber string) (*model.LabData, error) {
	param := strings.TrimSpace(fieldAt(fields, resultAnalyteField))
	value := strings.TrimSpace(fieldAt(fields, resultValueField))
	if param == "" || value == "" {
		return nil, nil
	}

	barcode := strings.TrimSpace(fieldAt(fields, resultSampleNumberField))
	if barcode == "" {
		barcode = patientSampleNumber
	}
	if barcode == "" {
		return nil, errNoSampleNumber
	}

	completedDate, err := parseCompletedDate(fieldAt(fields, resultCompletedDateField))
	if err != nil {
		return nil, err
	}

	return &model.LabData{
		Barcode:       barcode,
		Param:         param,
		Result:        value,
		Unit:          strings.TrimSpace(fieldAt(fields, resultUnitField)),
		CompletedDate: completedDate,
	}, nil
}

// parseCompletedDate parses the measurement time ("202607171358"; seconds are accepted too).
func parseCompletedDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)

	completedDate, err := time.Parse(completedDateLayout, value)
	if err == nil {
		return completedDate, nil
	}

	completedDate, err = time.Parse(completedDateLayoutWithSeconds, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to get completed date from %q: %w", value, err)
	}

	return completedDate, nil
}

// fieldAt returns the field at the index, or an empty string when the record is shorter.
func fieldAt(fields []string, index int) string {
	if index < len(fields) {
		return fields[index]
	}

	return ""
}
