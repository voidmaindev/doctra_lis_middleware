package driver

import (
	"strings"
	"testing"

	"github.com/voidmaindev/doctra_lis_middleware/log"
	"github.com/voidmaindev/doctra_lis_middleware/tcp"
)

func TestNewDriverKnowsEveryListedDriver(t *testing.T) {
	logger := &log.Logger{Disabled: true}

	for _, name := range Drivers() {
		t.Run(name, func(t *testing.T) {
			created, err := NewDriver(name, logger, nil, nil)
			if err != nil {
				t.Fatalf("NewDriver(%q) error = %v", name, err)
			}
			if created == nil {
				t.Fatalf("NewDriver(%q) returned no driver", name)
			}
		})
	}
}

func TestIsKeepAlive(t *testing.T) {
	const (
		heartbeat = "\x02" // Mindray BC-30s keep-alive byte, same value as STX
		message   = "\x0bMSH|first\r\x1c\r"
	)

	tests := []struct {
		name       string
		driverName string
		msg        string
		want       bool
	}{
		{name: "BC-30s heartbeat", driverName: "hl7_mindray_bc30s", msg: heartbeat, want: true},
		{name: "BC-30s heartbeats in one read", driverName: "hl7_mindray_bc30s", msg: heartbeat + heartbeat, want: true},
		{name: "BC-30s message", driverName: "hl7_mindray_bc30s", msg: message, want: false},
		{name: "BC-30s heartbeat with a message", driverName: "hl7_mindray_bc30s", msg: heartbeat + message, want: false},
		{name: "BC-30s empty read", driverName: "hl7_mindray_bc30s", msg: "", want: false},
		{name: "driver without keep-alive: the same byte is data (STX)", driverName: "text_dri_chem_nx600", msg: heartbeat, want: false},
		{name: "driver without keep-alive: line break only", driverName: "astm", msg: "\r\n", want: false},
		{name: "driver without keep-alive: HL7 message", driverName: "hl7_231", msg: message, want: false},
	}

	logger := &log.Logger{Disabled: true}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			created, err := NewDriver(tt.driverName, logger, nil, nil)
			if err != nil {
				t.Fatalf("NewDriver(%q) error = %v", tt.driverName, err)
			}

			if got := IsKeepAlive(created, tt.msg); got != tt.want {
				t.Errorf("IsKeepAlive(%q) = %v, want %v", tt.msg, got, tt.want)
			}
		})
	}
}

func TestGetRawDatas(t *testing.T) {
	const (
		enq = "\x05"
		eot = "\x04"
		stx = "\x02"
		etx = "\x03"
		vt  = "\x0b"
		fs  = "\x1c"

		heartbeat = "\x02" // Mindray BC-30s keep-alive byte, same value as STX
	)

	tests := []struct {
		name       string
		driverName string
		reads      []string
		want       []string
	}{
		{
			name:       "Accre 8 greeting is ignored and blocks sent in one read are separated",
			driverName: "astm_wondfo_accre_8",
			reads:      []string{"Network is connected!", enq + "first" + eot + enq + "second" + eot},
			want:       []string{"first", "second"},
		},
		{
			name:       "Accre 8 block split over two reads is joined",
			driverName: "astm_wondfo_accre_8",
			reads:      []string{enq + "fir", "st" + eot},
			want:       []string{"first"},
		},
		{
			name:       "NX600 record is cut at ETX and the BCC byte is dropped",
			driverName: "text_dri_chem_nx600",
			reads:      []string{stx + "R,first" + etx + "l", stx + "R,second" + etx + "("},
			want:       []string{"R,first", "R,second"},
		},
		{
			name:       "NX600 BCC byte equal to STX leaves a leading STX on the next record",
			driverName: "text_dri_chem_nx600",
			reads:      []string{stx + "R,first" + etx + stx, stx + "R,second" + etx + "("},
			want:       []string{"R,first", stx + "R,second"},
		},
		{
			name:       "Coatron M1 block split over three reads is cut at the empty line",
			driverName: "text_coatron_m1",
			reads: []string{
				"01 PT:  ", "  24.1 s\n", "          %=29\n          I=1.89\n\n\n",
				"02 PT:  ", "  13.6 s\n", "          %=98\n          I=1.01\n\n\n",
			},
			want: []string{
				"01 PT:    24.1 s\n          %=29\n          I=1.89",
				"\n02 PT:    13.6 s\n          %=98\n          I=1.01",
			},
		},
		{
			name:       "Coatron M1 empty lines split over reads delay the block until the next one ends",
			driverName: "text_coatron_m1",
			reads:      []string{"01 PT:    24.1 s\n", "\n", "02 PT:    13.6 s\n\n"},
			want:       []string{"01 PT:    24.1 s\n\n02 PT:    13.6 s"},
		},
		{
			name:       "EC90 session sent one frame per read is joined between ENQ and EOT",
			driverName: "astm_erba_ec90",
			reads:      []string{enq, "H|header" + etx + "93\r\n", stx + "2P|1|00002003" + etx + "FB\r\n", stx + "0L|1" + etx + "2C\r\n", eot},
			want:       []string{"H|header" + etx + "93\r\n" + stx + "2P|1|00002003" + etx + "FB\r\n" + stx + "0L|1" + etx + "2C\r\n"},
		},
		{
			name:       "EC90 repeated ENQ stays inside the raw data",
			driverName: "astm_erba_ec90",
			reads:      []string{enq, enq, "H|header" + etx + "93\r\n", eot},
			want:       []string{enq + "H|header" + etx + "93\r\n"},
		},
		{
			name:       "FS-114 messages are cut between VT and FS and the trailing CR is dropped",
			driverName: "hl7_wondfo_finecare_fs114",
			reads:      []string{vt + "MSH|first\rOBX|1\r" + fs + "\r", vt + "MSH|second\r" + fs + "\r" + vt + "MSH|third\r" + fs + "\r"},
			want:       []string{"MSH|first\rOBX|1\r", "MSH|second\r", "MSH|third\r"},
		},
		{
			name:       "FS-114 message split over two reads is joined",
			driverName: "hl7_wondfo_finecare_fs114",
			reads:      []string{vt + "MSH|first\rOBX", "|1\r" + fs + "\r"},
			want:       []string{"MSH|first\rOBX|1\r"},
		},
		{
			name:       "BC-30s heartbeats around the messages are dropped",
			driverName: "hl7_mindray_bc30s",
			reads:      []string{heartbeat, heartbeat, vt + "MSH|first\rOBX|1\r" + fs + "\r", heartbeat, vt + "MSH|second\r" + fs + "\r" + heartbeat},
			want:       []string{"MSH|first\rOBX|1\r", "MSH|second\r"},
		},
		{
			name:       "BC-30s heartbeat inside a message split over reads is removed",
			driverName: "hl7_mindray_bc30s",
			reads:      []string{vt + "MSH|first\rOBX", heartbeat, heartbeat + "|1\r" + fs + "\r"},
			want:       []string{"MSH|first\rOBX|1\r"},
		},
	}

	logger := &log.Logger{Disabled: true}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			created, err := NewDriver(tt.driverName, logger, nil, nil)
			if err != nil {
				t.Fatalf("NewDriver(%q) error = %v", tt.driverName, err)
			}

			got := []string{}
			prevData := &tcp.PrevData{}
			for _, read := range tt.reads {
				// Same order as the device server: replacements first, then framing.
				for old, replacement := range created.DataToBeReplaced() {
					read = strings.ReplaceAll(read, old, replacement)
				}
				got = append(got, GetRawDatas(created, read, prevData)...)
			}

			if len(got) != len(tt.want) {
				t.Fatalf("got %d raw datas %q, want %d", len(got), got, len(tt.want))
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("raw data %d = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}
