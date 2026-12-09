package driver_text_coatron_m1

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/model"
)

const (
	lineFeed       = "\n"
	carriageReturn = "\r"

	// Header line: "<result number> <test>:", optionally followed by the clotting time.
	headerEnd        = ":"
	headerFieldCount = 2
	decimalDigits    = "0123456789"

	// Calculated values are printed as "<label>=<value>" ("%=29", "I = 1.03").
	labelSeparator = "="
	labelPercent   = "%"
	labelINR       = "I"

	paramSeparator = " "
	paramSuffixINR = "INR"
	unitPercent    = "%"
	unitSeparator  = " "

	// A measurement without a detected clot is printed as "+++.+ s".
	failedResultPrefix = "+++"
)

var errUnmarshalFailed = errors.New("failed to unmarshal raw data")

// resultValue is one value of a result block.
type resultValue struct {
	param        string
	result       string
	unit         string
	isCalculated bool
}

// Unmarshal unmarshals the raw data (one or more printed result blocks) to the lab data.
func (d *Driver_text_coatron_m1) Unmarshal(rawData string) (labDatas []*model.LabData, additionalData map[string]interface{}, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Error("unknown error occurred while unmarshalling raw data: " + fmt.Sprint(r))
			labDatas = []*model.LabData{}
			err = errUnmarshalFailed
		}
	}()

	// The analyzer sends no date or time, so the time of receipt is used.
	completedDate := time.Now()

	for _, block := range splitBlocks(rawData) {
		labDatas = append(labDatas, blockLabDatas(block, completedDate)...)
	}

	return labDatas, nil, nil
}

// splitBlocks splits the raw data into result blocks: groups of non-empty lines, trimmed.
func splitBlocks(rawData string) [][]string {
	blocks := [][]string{}
	block := []string{}

	for _, line := range strings.Split(strings.ReplaceAll(rawData, carriageReturn, ""), lineFeed) {
		line = strings.TrimSpace(line)
		if line != "" {
			block = append(block, line)
			continue
		}

		if len(block) > 0 {
			blocks = append(blocks, block)
			block = []string{}
		}
	}

	if len(block) > 0 {
		blocks = append(blocks, block)
	}

	return blocks
}

// blockLabDatas converts a result block to lab datas. A block without a header (the "MEAN:" block
// of a double determination) or with a failed measurement gives no lab data.
func blockLabDatas(block []string, completedDate time.Time) []*model.LabData {
	resultID, test, firstValue, ok := parseHeader(block[0])
	if !ok {
		return nil
	}

	valueLines := block[1:]
	if firstValue != "" {
		valueLines = append([]string{firstValue}, valueLines...)
	}

	labDatas := []*model.LabData{}
	for _, value := range blockValues(valueLines, test) {
		if !strings.HasPrefix(value.result, failedResultPrefix) {
			labDatas = append(labDatas, &model.LabData{
				Barcode:       resultID,
				Index:         uint(len(labDatas) + 1),
				Param:         value.param,
				Result:        value.result,
				Unit:          value.unit,
				CompletedDate: completedDate,
			})
			continue
		}

		if !value.isCalculated {
			return nil
		}
	}

	return labDatas
}

// parseHeader parses the header line "<result number> <test>:" and returns the text that follows it.
func parseHeader(line string) (resultID string, test string, firstValue string, ok bool) {
	header, rest, found := strings.Cut(line, headerEnd)
	if !found {
		return "", "", "", false
	}

	parts := strings.Fields(header)
	if len(parts) != headerFieldCount || strings.Trim(parts[0], decimalDigits) != "" {
		return "", "", "", false
	}

	return parts[0], parts[1], strings.TrimSpace(rest), true
}

// blockValues parses the value lines of a block: the measured value first, then the calculated ones.
func blockValues(lines []string, test string) []resultValue {
	values := []resultValue{}
	hasMeasured := false

	for _, line := range lines {
		value, ok := parseValueLine(line, test)
		if !ok || (!value.isCalculated && hasMeasured) {
			continue
		}

		hasMeasured = hasMeasured || !value.isCalculated
		values = append(values, value)
	}

	return values
}

// parseValueLine parses a measured value ("24.1 s") or a calculated value ("%=29", "I = 1.03").
func parseValueLine(line string, test string) (resultValue, bool) {
	label, result, isCalculated := strings.Cut(line, labelSeparator)
	if isCalculated {
		label = strings.TrimSpace(label)
		result = strings.TrimSpace(result)
		if label == "" || result == "" {
			return resultValue{}, false
		}

		return calculatedValue(test, label, result), true
	}

	parts := strings.Fields(line)
	if len(parts) == 0 {
		return resultValue{}, false
	}

	return resultValue{param: test, result: parts[0], unit: strings.Join(parts[1:], unitSeparator)}, true
}

// calculatedValue names a calculated value after its test: "PT %" (activity), "PT INR", or "<test> <label>".
func calculatedValue(test string, label string, result string) resultValue {
	value := resultValue{param: test + paramSeparator + label, result: result, isCalculated: true}

	switch label {
	case labelPercent:
		value.unit = unitPercent
	case labelINR:
		value.param = test + paramSeparator + paramSuffixINR
	}

	return value
}
