package driver_astm_erba_ec90

import (
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
)

// Frames captured from an EC90 (see _samples/MedHouse/Erba_Mannheim_2026-10-30.log).
// The header frame is sent without STX and frame number.
const (
	frameHeader  = "H|\\^&|EC90|04766|A.2|202607171450\x0393\r\n"
	framePatient = "\x022P|1|00002003||||||||||||||\x03FB\r\n"
	frameOrder   = "\x023OBR|1|00002003|Cocxalashvili levan|Service||||||||||\x03E8\r\n"
	frameNa      = "\x024OBX|1|00002003|TYPE|Na|145.2|mmol/l|17||||202607171358|\x03B3\r\n"
	frameK       = "\x025OBX|2|00002003|TYPE|K|5.72|mmol/l|17||||202607171358|\x0323\r\n"
	frameICa     = "\x026OBX|3|00002003|TYPE|iCa|1.41|mmol/l|17||||202607171358|\x03DF\r\n"
	frameCl      = "\x027OBX|4|00002003|TYPE|Cl|107.3|mmol/l|17||||202607171358|\x03B8\r\n"
	frameEnd     = "\x020L|1\x032C\r\n"

	sampleSession = frameHeader + framePatient + frameOrder + frameNa + frameK + frameICa + frameCl + frameEnd
)

// Frames derived from the captured ones to cover what the capture does not contain.
const (
	frameNaNoSampleNumber = "\x024OBX|1||TYPE|Na|145.2|mmol/l|17||||202607171358|\x03B3\r\n"
	frameNaNoValue        = "\x024OBX|1|00002003|TYPE|Na||mmol/l|17||||202607171358|\x03B3\r\n"
	frameNaWithSeconds    = "\x024OBX|1|00002003|TYPE|Na|145.2|mmol/l|17||||20260717135842|\x03B3\r\n"
	frameNaBadDate        = "\x024OBX|1|00002003|TYPE|Na|145.2|mmol/l|17||||17.07.2026|\x03B3\r\n"
	frameNaFirstHalf      = "\x024OBX|1|00002003|TYPE|Na|14\x17A1\r\n"
	frameNaSecondHalf     = "\x0255.2|mmol/l|17||||202607171358|\x03B3\r\n"
	framePatientNoNumber  = "\x022P|1|||||||||||||||\x03FB\r\n"
	frameSecondPatient    = "\x021P|2|00002004||||||||||||||\x03FC\r\n"
	frameSecondPatientCl  = "\x022OBX|1|00002004|TYPE|Cl|108.6|mmol/l|17||||202607171455|\x03BB\r\n"
)

type wantLabData struct {
	barcode       string
	index         uint
	param         string
	result        string
	unit          string
	completedDate time.Time
}

func TestUnmarshal(t *testing.T) {
	measuredAt := time.Date(2026, 7, 17, 13, 58, 0, 0, time.UTC)
	measuredAtWithSeconds := time.Date(2026, 7, 17, 13, 58, 42, 0, time.UTC)
	secondMeasuredAt := time.Date(2026, 7, 17, 14, 55, 0, 0, time.UTC)

	fullPanel := []wantLabData{
		{"00002003", 1, "Na", "145.2", "mmol/l", measuredAt},
		{"00002003", 2, "K", "5.72", "mmol/l", measuredAt},
		{"00002003", 3, "iCa", "1.41", "mmol/l", measuredAt},
		{"00002003", 4, "Cl", "107.3", "mmol/l", measuredAt},
	}

	tests := []struct {
		name    string
		rawData string
		want    []wantLabData
		wantErr bool
	}{
		{
			name:    "captured session",
			rawData: sampleSession,
			want:    fullPanel,
		},
		{
			name:    "ENQ repeated by the analyzer is dropped",
			rawData: "\x05" + sampleSession,
			want:    fullPanel,
		},
		{
			name:    "header frame with STX and frame number",
			rawData: "\x021" + sampleSession,
			want:    fullPanel,
		},
		{
			name:    "result without a value is skipped",
			rawData: frameHeader + framePatient + frameNaNoValue + frameK + frameEnd,
			want:    []wantLabData{{"00002003", 1, "K", "5.72", "mmol/l", measuredAt}},
		},
		{
			name:    "sample number falls back to the patient record",
			rawData: frameHeader + framePatient + frameNaNoSampleNumber + frameEnd,
			want:    []wantLabData{{"00002003", 1, "Na", "145.2", "mmol/l", measuredAt}},
		},
		{
			name:    "date with seconds",
			rawData: frameHeader + framePatient + frameNaWithSeconds + frameEnd,
			want:    []wantLabData{{"00002003", 1, "Na", "145.2", "mmol/l", measuredAtWithSeconds}},
		},
		{
			name:    "record split over an intermediate frame is joined",
			rawData: frameHeader + framePatient + frameNaFirstHalf + frameNaSecondHalf + frameEnd,
			want:    []wantLabData{{"00002003", 1, "Na", "145.2", "mmol/l", measuredAt}},
		},
		{
			name:    "index restarts for the next sample",
			rawData: frameHeader + framePatient + frameNa + frameK + frameSecondPatient + frameSecondPatientCl + frameEnd,
			want: []wantLabData{
				{"00002003", 1, "Na", "145.2", "mmol/l", measuredAt},
				{"00002003", 2, "K", "5.72", "mmol/l", measuredAt},
				{"00002004", 1, "Cl", "108.6", "mmol/l", secondMeasuredAt},
			},
		},
		{
			name:    "session without results",
			rawData: frameHeader + framePatient + frameOrder + frameEnd,
			want:    nil,
		},
		{
			name:    "no sample number anywhere is an error",
			rawData: frameHeader + framePatientNoNumber + frameNaNoSampleNumber + frameEnd,
			wantErr: true,
		},
		{
			name:    "unknown date format is an error",
			rawData: frameHeader + framePatient + frameNaBadDate + frameEnd,
			wantErr: true,
		},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			labDatas, _, err := d.Unmarshal(tt.rawData)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Unmarshal() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if len(labDatas) != len(tt.want) {
				t.Fatalf("got %d lab datas, want %d", len(labDatas), len(tt.want))
			}

			for i, labData := range labDatas {
				got := wantLabData{labData.Barcode, labData.Index, labData.Param, labData.Result, labData.Unit, labData.CompletedDate}
				if got != tt.want[i] {
					t.Errorf("lab data %d = %+v, want %+v", i, got, tt.want[i])
				}
			}
		})
	}
}

func TestSplitRecords(t *testing.T) {
	tests := []struct {
		name    string
		rawData string
		want    []string
	}{
		{
			name:    "captured frames, header without STX",
			rawData: frameHeader + framePatient + frameEnd,
			want:    []string{"H|\\^&|EC90|04766|A.2|202607171450", "P|1|00002003||||||||||||||", "L|1"},
		},
		{
			name:    "intermediate frame",
			rawData: frameNaFirstHalf + frameNaSecondHalf,
			want:    []string{"OBX|1|00002003|TYPE|Na|145.2|mmol/l|17||||202607171358|"},
		},
		{
			name:    "only control characters",
			rawData: "\x05\x05",
			want:    []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitRecords(tt.rawData)

			if len(got) != len(tt.want) {
				t.Fatalf("got %d records %q, want %d", len(got), got, len(tt.want))
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("record %d = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestReceivedSimpleACK(t *testing.T) {
	tests := []struct {
		name string
		msg  string
		want bool
	}{
		{name: "ACK", msg: "\x06", want: true},
		{name: "ENQ", msg: "\x05", want: false},
		{name: "frame", msg: framePatient, want: false},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := d.ReceivedSimpleACK(tt.msg); got != tt.want {
				t.Errorf("ReceivedSimpleACK(%q) = %v, want %v", tt.msg, got, tt.want)
			}
		})
	}
}
