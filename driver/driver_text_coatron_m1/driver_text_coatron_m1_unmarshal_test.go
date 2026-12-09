package driver_text_coatron_m1

import (
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
)

// Result blocks captured from a Coatron M1 (see _samples/MedHouse/Coatron_M1.log), as the framing
// hands them over: cut at the first empty line, the leftover line feed leading the next block.
const (
	sampleFirstResult = "01 PT:    24.1 s\n          %=29\n          I=1.89"

	sampleNextResult = "\n02 PT:    13.6 s\n          %=98\n          I=1.01"

	sampleTwoResults = "03 PT:    14.7 s\n          %=76\n          I=1.10\n\n\n" +
		"04 PT:    14.4 s\n          %=82\n          I=1.07"
)

// Result blocks built from the print examples in the Coatron M1 operation manual (14.6, 15).
const (
	sampleManualLayout = "01 PT:\n   12.6 s\n   %=95\n   I = 1.03"

	sampleNoCalibration = "07 PT:    12.6 s"

	sampleOtherTest = "12 FIB:\r\n   10.2 s\r\n   mg/dL = 300"

	sampleMean = "MEAN:\n   12.9 s\n   %=90\n   I = 1.19"

	sampleNoClot = "05 PT:  +++.+ s\n          %=0\n          I=0.00"

	sampleFailedCalculation = "06 PT:    12.6 s\n          %=+++\n          I=1.03"
)

type wantLabData struct {
	barcode string
	index   uint
	param   string
	result  string
	unit    string
}

func TestUnmarshal(t *testing.T) {
	tests := []struct {
		name    string
		rawData string
		want    []wantLabData
	}{
		{
			name:    "captured result",
			rawData: sampleFirstResult,
			want:    []wantLabData{{"01", 1, "PT", "24.1", "s"}, {"01", 2, "PT %", "29", "%"}, {"01", 3, "PT INR", "1.89", ""}},
		},
		{
			name:    "line feed left over from the previous block is ignored",
			rawData: sampleNextResult,
			want:    []wantLabData{{"02", 1, "PT", "13.6", "s"}, {"02", 2, "PT %", "98", "%"}, {"02", 3, "PT INR", "1.01", ""}},
		},
		{
			name:    "two blocks in one raw data",
			rawData: sampleTwoResults,
			want: []wantLabData{
				{"03", 1, "PT", "14.7", "s"}, {"03", 2, "PT %", "76", "%"}, {"03", 3, "PT INR", "1.10", ""},
				{"04", 1, "PT", "14.4", "s"}, {"04", 2, "PT %", "82", "%"}, {"04", 3, "PT INR", "1.07", ""},
			},
		},
		{
			name:    "value below the header and spaces around the equals sign",
			rawData: sampleManualLayout,
			want:    []wantLabData{{"01", 1, "PT", "12.6", "s"}, {"01", 2, "PT %", "95", "%"}, {"01", 3, "PT INR", "1.03", ""}},
		},
		{
			name:    "result without calculated values",
			rawData: sampleNoCalibration,
			want:    []wantLabData{{"07", 1, "PT", "12.6", "s"}},
		},
		{
			name:    "other test, CRLF line ends, unknown label is kept in the param",
			rawData: sampleOtherTest,
			want:    []wantLabData{{"12", 1, "FIB", "10.2", "s"}, {"12", 2, "FIB mg/dL", "300", ""}},
		},
		{
			name:    "mean block has no result number and is ignored",
			rawData: sampleMean,
			want:    nil,
		},
		{
			name:    "measurement without a clot is ignored",
			rawData: sampleNoClot,
			want:    nil,
		},
		{
			name:    "failed calculated value is skipped",
			rawData: sampleFailedCalculation,
			want:    []wantLabData{{"06", 1, "PT", "12.6", "s"}, {"06", 2, "PT INR", "1.03", ""}},
		},
		{
			name:    "text that is not a result block is ignored",
			rawData: "TECO Coatron M1\nSelftest: OK",
			want:    nil,
		},
		{
			name:    "only line feeds",
			rawData: "\n",
			want:    nil,
		},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := time.Now()
			labDatas, additionalData, err := d.Unmarshal(tt.rawData)
			after := time.Now()

			if err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			if additionalData != nil {
				t.Errorf("additional data = %v, want nil", additionalData)
			}
			if len(labDatas) != len(tt.want) {
				t.Fatalf("got %d lab datas, want %d", len(labDatas), len(tt.want))
			}

			for i, labData := range labDatas {
				got := wantLabData{labData.Barcode, labData.Index, labData.Param, labData.Result, labData.Unit}
				if got != tt.want[i] {
					t.Errorf("lab data %d = %+v, want %+v", i, got, tt.want[i])
				}
				if labData.CompletedDate.Before(before) || labData.CompletedDate.After(after) {
					t.Errorf("lab data %d completed date = %v, want the time of receipt", i, labData.CompletedDate)
				}
			}
		})
	}
}

func TestParseHeader(t *testing.T) {
	tests := []struct {
		name           string
		line           string
		wantResultID   string
		wantTest       string
		wantFirstValue string
		wantOK         bool
	}{
		{name: "header only", line: "01 PT:", wantResultID: "01", wantTest: "PT", wantOK: true},
		{name: "header with the value", line: "12 aPTT:    31.5 s", wantResultID: "12", wantTest: "aPTT", wantFirstValue: "31.5 s", wantOK: true},
		{name: "no result number", line: "MEAN:"},
		{name: "result number is not a number", line: "A1 PT:"},
		{name: "no colon", line: "01 PT"},
		{name: "calculated value", line: "I = 1.03"},
		{name: "empty", line: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resultID, test, firstValue, ok := parseHeader(tt.line)

			if ok != tt.wantOK || resultID != tt.wantResultID || test != tt.wantTest || firstValue != tt.wantFirstValue {
				t.Errorf("parseHeader(%q) = (%q, %q, %q, %v), want (%q, %q, %q, %v)", tt.line,
					resultID, test, firstValue, ok, tt.wantResultID, tt.wantTest, tt.wantFirstValue, tt.wantOK)
			}
		})
	}
}
