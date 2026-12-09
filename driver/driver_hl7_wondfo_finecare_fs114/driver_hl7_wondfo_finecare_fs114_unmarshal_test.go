package driver_hl7_wondfo_finecare_fs114

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
)

// Segments captured from a Finecare FS-114 (see _samples/MedHouse/wondfo_finecare_2026-10-30.log),
// VT and FS removed by the framing.
const (
	headerTSH = "MSH|^~\\&|QIAnalyzer|荧光定量分析仪^FS1142405202070^FS-114||^^|20261030154029||ORU^R01^ORU_R01|17899|P|2.4||||0|CHN|Unicode||||\r"
	headerCRP = "MSH|^~\\&|QIAnalyzer|荧光定量分析仪^FS1142405202070^FS-114||^^|20261030154154||ORU^R01^ORU_R01|17909|P|2.4||||0|CHN|Unicode||||\r"

	patientNamed   = "PID|17900||^^||cocxalashvili levani|||O||||||||||||||||||||||||||||\r"
	patientUnnamed = "PID|17922||^^|||||O||||||||||||||||||||||||||||\r"

	orderTSH = "OBR|FS1142405202070_18_20261030152808|F2201260C|18||||20261030152808||||||||Serum/Plasma|||||||||||||||||||||||||||||||\r"
	orderCRP = "OBR|FS1142405202070_9_20261030120502|F2011BC0D|9||||20261030120502||||||||Serum/Plasma|||||||||||||||||||||||||||||||\r"

	resultTSH   = "OBX|FS1142405202070_18_20261030152808_0|NM|22|TSH|0.60|mIU/L|0.3-4.2|TSH^22|||F||0.596159|20261030152808||||||\r"
	resultCRP   = "OBX|FS1142405202070_9_20261030120502_0|NM|0|CRP|5.2|mg/L|0-10.0|CRP^0|||F||5.17718|20261030120502||||||\r"
	resultHsCRP = "OBX|FS1142405202070_9_20261030120502_1|NM|46|hsCRP|>5|mg/L|0-1.0|hsCRP^46|||F||5.17718|20261030120502||||||\r"
	resultVitD  = "OBX|FS1142405202070_16_20261030145458_0|NM|30|Vitamin D|17.21|ng/mL|X≤20: Deficient;20<X<30: Insufficient;30≤X≤100: Sufficient;X>100: Toxic|Vitamin D^30|||F||11.515|20261030145458||||||\r"

	sampleTSH = headerTSH + patientNamed + orderTSH + resultTSH
	sampleCRP = headerCRP + patientNamed + orderCRP + resultCRP + resultHsCRP
)

// Segments derived from the captured ones to cover what the capture does not contain.
const (
	headerNoControlID = "MSH|^~\\&|QIAnalyzer|荧光定量分析仪^FS1142405202070^FS-114||^^|20261030154029||ORU^R01^ORU_R01||P|2.4||||0|CHN|Unicode||||\r"

	patientWithID = "PID|17900||^2610300042^||cocxalashvili levani|||O||||||||||||||||||||||||||||\r"

	orderNoTestNumber = "OBR|FS1142405202070_18_20261030152808|F2201260C|||||20261030152808||||||||Serum/Plasma||\r"

	resultTSHNoDate  = "OBX|FS1142405202070_18_20261030152808_0|NM|22|TSH|0.60|mIU/L|0.3-4.2|TSH^22|||F||0.596159|||||||\r"
	resultTSHBadDate = "OBX|FS1142405202070_18_20261030152808_0|NM|22|TSH|0.60|mIU/L|0.3-4.2|TSH^22|||F||0.596159|30.10.2026||||||\r"
	resultTSHNoName  = "OBX|FS1142405202070_18_20261030152808_0|NM|22||0.60|mIU/L|0.3-4.2|^22|||F||0.596159|20261030152808||||||\r"
	resultTSHNoValue = "OBX|FS1142405202070_18_20261030152808_0|NM|22|TSH||mIU/L|0.3-4.2|TSH^22|||F|||20261030152808||||||\r"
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
	const patientName = "cocxalashvili levani"

	tshTime := time.Date(2026, 10, 30, 15, 28, 8, 0, time.UTC)
	crpTime := time.Date(2026, 10, 30, 12, 5, 2, 0, time.UTC)
	vitDTime := time.Date(2026, 10, 30, 14, 54, 58, 0, time.UTC)
	tsh := wantLabData{patientName, 1, "TSH", "0.60", "mIU/L", tshTime}

	tests := []struct {
		name      string
		rawData   string
		want      []wantLabData
		wantAckID string
		wantErr   bool
	}{
		{
			name:      "one result, barcode from the name field",
			rawData:   sampleTSH,
			want:      []wantLabData{tsh},
			wantAckID: "17899",
		},
		{
			name:    "two results, sign kept in the value",
			rawData: sampleCRP,
			want: []wantLabData{
				{patientName, 1, "CRP", "5.2", "mg/L", crpTime},
				{patientName, 2, "hsCRP", ">5", "mg/L", crpTime},
			},
			wantAckID: "17909",
		},
		{
			name:      "UTF-8 reference range and a name with a space",
			rawData:   headerTSH + patientNamed + orderTSH + resultVitD,
			want:      []wantLabData{{patientName, 1, "Vitamin D", "17.21", "ng/mL", vitDTime}},
			wantAckID: "17899",
		},
		{
			name:      "patient ID wins over the name",
			rawData:   headerTSH + patientWithID + orderTSH + resultTSH,
			want:      []wantLabData{{"2610300042", 1, "TSH", "0.60", "mIU/L", tshTime}},
			wantAckID: "17899",
		},
		{
			name:      "empty name falls back to the test number of the meter",
			rawData:   headerTSH + patientUnnamed + orderTSH + resultTSH,
			want:      []wantLabData{{"18", 1, "TSH", "0.60", "mIU/L", tshTime}},
			wantAckID: "17899",
		},
		{
			name:      "LF segment ends, date from the order, item code as the param",
			rawData:   strings.ReplaceAll(headerTSH+patientNamed+orderTSH+resultTSHNoName+resultTSHNoDate, "\r", "\n"),
			want:      []wantLabData{{patientName, 1, "22", "0.60", "mIU/L", tshTime}, {patientName, 2, "TSH", "0.60", "mIU/L", tshTime}},
			wantAckID: "17899",
		},
		{
			name:      "result without a value is skipped",
			rawData:   headerTSH + patientNamed + orderTSH + resultTSHNoValue + resultTSH,
			want:      []wantLabData{tsh},
			wantAckID: "17899",
		},
		{
			name:      "message without results is acknowledged and gives no lab data",
			rawData:   headerTSH + patientNamed + orderTSH,
			want:      nil,
			wantAckID: "17899",
		},
		{
			name:    "no patient ID, name or test number is an error",
			rawData: headerTSH + patientUnnamed + orderNoTestNumber + resultTSH,
			wantErr: true,
		},
		{
			name:    "unknown date format is an error",
			rawData: headerTSH + patientNamed + orderTSH + resultTSHBadDate,
			wantErr: true,
		},
		{
			name:    "no control ID is an error",
			rawData: headerNoControlID + patientNamed + orderTSH + resultTSH,
			wantErr: true,
		},
		{
			name:    "no MSH segment is an error",
			rawData: patientNamed + orderTSH + resultTSH,
			wantErr: true,
		},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			labDatas, additionalData, err := d.Unmarshal(tt.rawData)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Unmarshal() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if additionalData != nil {
					t.Errorf("additional data = %v, want none: a failed message must not be acknowledged", additionalData)
				}
				return
			}

			ackMsg, _ := additionalData[ackDataKey].(string)
			if wantAck := "\rMSA|AA|" + tt.wantAckID + "|"; !strings.Contains(ackMsg, wantAck) {
				t.Errorf("ACK = %q, want it to contain %q", ackMsg, wantAck)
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

func TestBuildACK(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 20, 30, 0, time.UTC)

	tests := []struct {
		name    string
		header  string
		want    string
		wantErr bool
	}{
		{
			name:   "captured header",
			header: headerTSH,
			want: "\x0bMSH|^~\\&|LIS||QIAnalyzer|荧光定量分析仪^FS1142405202070^FS-114|20261209102030||ACK^R01|17899|P|2.4||||0|CHN|Unicode\r" +
				"MSA|AA|17899|Message accepted|||0|\r\x1c\r",
		},
		{
			name:   "short header",
			header: "MSH|^~\\&|QIAnalyzer|FS-114|||20261030154029||ORU^R01|7|P|2.4\r",
			want:   "\x0bMSH|^~\\&|LIS||QIAnalyzer|FS-114|20261209102030||ACK^R01|7|P|2.4||||||\rMSA|AA|7|Message accepted|||0|\r\x1c\r",
		},
		{
			name:    "no control ID",
			header:  headerNoControlID,
			wantErr: true,
		},
		{
			name:    "no header",
			header:  "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildACK(findSegment(splitSegments(tt.header), segmentHeader), now)

			if (err != nil) != tt.wantErr {
				t.Fatalf("buildACK() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("buildACK() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPostUnmarshalActions(t *testing.T) {
	const ackMsg = "\x0bMSH|^~\\&|LIS\rMSA|AA|17909|Message accepted|||0|\r\x1c\r"

	tests := []struct {
		name  string
		data  map[string]interface{}
		calls int
		want  string
	}{
		{name: "ACK is sent once for a message with two results", data: map[string]interface{}{ackDataKey: ackMsg}, calls: 2, want: ackMsg},
		{name: "no ACK in the data", data: map[string]interface{}{}, calls: 1, want: ""},
		{name: "no data (failed message)", data: nil, calls: 1, want: ""},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverConn, meterConn := net.Pipe()
			received := make(chan string)
			go func() {
				sent, _ := io.ReadAll(meterConn)
				received <- string(sent)
			}()

			for call := 0; call < tt.calls; call++ {
				if err := d.PostUnmarshalActions(serverConn, tt.data); err != nil {
					t.Fatalf("PostUnmarshalActions() call %d error = %v", call+1, err)
				}
			}
			if err := serverConn.Close(); err != nil {
				t.Fatalf("failed to close the connection: %v", err)
			}

			if got := <-received; got != tt.want {
				t.Errorf("sent %q, want %q", got, tt.want)
			}
		})
	}
}
