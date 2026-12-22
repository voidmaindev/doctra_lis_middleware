package driver_hl7_mindray_bc30s

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/voidmaindev/doctra_lis_middleware/log"
)

// Segments of the sample message in the Mindray "BC-20S&30S Communication Protocol V1.0",
// section 4.6.1 (VT and FS removed by the framing). There is no capture of a real analyzer yet.
const (
	headerSample = "MSH|^~\\&|||||20150120161704||ORU^R01|1|P|2.3.1||||||UNICODE\r"
	patient      = "PID|1||binglihao^^^^MR||^zhangsan||19820123000000|Male\r"
	visit        = "PV1|1|Zhuyuan|ICU^^chuanghao\r"
	orderSample  = "OBR|1||dz-1-19|00001^Automated Count^99MRC||20141013101300|20141013125435|||lisi||||20141013121200||||||||||HM\r"

	sampleAttributes = "OBX|1|IS|08001^Take Mode^99MRC||O||||||F\r" +
		"OBX|2|IS|08002^Blood Mode^99MRC||W||||||F\r" +
		"OBX|3|IS|01002^Ref Group^99MRC||Adult Male||||||F\r" +
		"OBX|4|NM|30525-0^Age^LN||32|yr|||||F\r" +
		"OBX|5|ST|01001^Remark^99MRC||beizhu||||||F\r"

	resultWBC = "OBX|6|NM|6690-2^WBC^LN||5.2|10*9/L|4.0-10.0|N|||F\r"

	resultsAfterWBC = "OBX|7|NM|731-0^LYM#^LN||2.2|10*9/L|0.8-4.0|N|||F\r" +
		"OBX|8|NM|736-9^LYM%^LN||42.4|%|20.0-40.0|H~N|||F\r" +
		"OBX|9|NM|789-8^RBC^LN||3.03|10*12/L|4.00-5.50|L~N|||F\r" +
		"OBX|10|NM|718-7^HGB^LN||96|g/L|120-160|L~N|||F\r" +
		"OBX|11|NM|787-2^MCV^LN||96.1|fL|80.0-100.0|N|||F\r" +
		"OBX|12|NM|785-6^MCH^LN||31.7|pg|27.0-34.0|N|||F\r" +
		"OBX|13|NM|786-4^MCHC^LN||330|g/L|320-360|N|||F\r" +
		"OBX|14|NM|788-0^RDW-CV^LN||17.8|%|11.0-16.0|H~N|||F\r" +
		"OBX|15|NM|21000-5^RDW-SD^LN||63.7|fL|35.0-56.0|H~N|||F\r" +
		"OBX|16|NM|4544-3^HCT^LN||29.1|%|40.0-54.0|L~N|||F\r" +
		"OBX|17|NM|777-3^PLT^LN||235|10*9/L|100-300|N|||F\r" +
		"OBX|18|NM|32623-1^MPV^LN||11.0|fL|6.5-12.0|N|||F\r" +
		"OBX|19|NM|32207-3^PDW^LN||16.5||15.0-17.0|N|||F\r" +
		"OBX|20|NM|10002^PCT^99MRC||0.258|%|0.108-0.282|N|||F\r" +
		"OBX|21|NM|10027^MID#^99MRC||0.7|10*9/L|0.1-1.5|N|||F\r" +
		"OBX|22|NM|10029^MID%^99MRC||12.5|%|3.0-15.0|N|||F\r" +
		"OBX|23|NM|10028^GRAN#^99MRC||2.4|10*9/L|2.0-7.0|N|||F\r" +
		"OBX|24|NM|10030^GRAN%^99MRC||45.1|%|50.0-70.0|L~N|||F\r" +
		"OBX|25|NM|10013^PLCC^99MRC||83|10*9/L|30-90|N|||F\r" +
		"OBX|26|NM|10014^PLCR^99MRC||35.2|%|11.0-45.0|N|||F\r"

	histogram = "OBX|27|NM|15004^WBC Histogram. Meta Length^99MRC||1||||||F\r" +
		"OBX|28|NM|15009^WBC Histogram. Total^99MRC||128||||||F\r" +
		"OBX|29|NM|15010^WBC Lym left line.^99MRC||8||||||F\r" +
		"OBX|33|ED|15000^WBC Histogram. Binary^99MRC||^Application^Octer-stream^Base64^AAAAAAABAwkVKUZjdn59d21gUUQ6MSsmIh8dHBsbGhgXFhYWFhcWFRQTExQU=||||||F\r" +
		"OBX|34|NM|15051^RBC Histogram. Left Line^99MRC||17||||||F\r" +
		"OBX|42|NM|15117^PLT Histogram. Total^99MRC||128||||||F\r"

	sampleMessage = headerSample + patient + visit + orderSample + sampleAttributes + resultWBC + resultsAfterWBC + histogram
)

// Segments derived from the documented ones to cover what the sample message does not contain.
const (
	headerQC          = "MSH|^~\\&|||||20150120161704||ORU^R01|7|Q|2.3.1||||||UNICODE\r"
	headerQuery       = "MSH|^~\\&|||||20150120161704||ORM^O01|4|P|2.3.1||||||UNICODE\r"
	headerNoControlID = "MSH|^~\\&|||||20150120161704||ORU^R01||P|2.3.1||||||UNICODE\r"
	queryOrder        = "ORC|RF||SampleID||IP\r"

	orderNoSampleID = "OBR|1|||00001^Automated Count^99MRC||20141013101300|20141013125435\r"
	orderNoDate     = "OBR|1||dz-1-19|00001^Automated Count^99MRC||20141013101300|\r"
	orderBadDate    = "OBR|1||dz-1-19|00001^Automated Count^99MRC||20141013101300|13.10.2014\r"
	orderQC         = "OBR|1||3|00003^LJ QCR^99MRC|||20141013125435\r"

	resultResearchUse = "OBX|7|NM|26477-0^*ALY#^LN||0.1|10*9/L|0.0-0.2|N|||F\r"
	resultSpacedName  = "OBX|8|NM|10027^ MID #^99MRC||0.7|10*9/L|0.1-1.5|N|||F\r"
	resultNoName      = "OBX|9|NM|789-8^^LN||3.03|10*12/L|4.00-5.50|L~N|||F\r"
	resultNoValue     = "OBX|10|NM|718-7^HGB^LN|||g/L|120-160||||F\r"
	resultQCLevel     = "OBX|1|IS|05001^Qc Level^99MRC||M||||||F\r"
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
	const sampleID = "dz-1-19"

	analysisTime := time.Date(2014, 10, 13, 12, 54, 35, 0, time.UTC)
	row := func(index uint, param, result, unit string) wantLabData {
		return wantLabData{sampleID, index, param, result, unit, analysisTime}
	}

	fullSample := []wantLabData{
		row(1, "WBC", "5.2", "10*9/L"), row(2, "LYM#", "2.2", "10*9/L"), row(3, "LYM%", "42.4", "%"),
		row(4, "RBC", "3.03", "10*12/L"), row(5, "HGB", "96", "g/L"), row(6, "MCV", "96.1", "fL"),
		row(7, "MCH", "31.7", "pg"), row(8, "MCHC", "330", "g/L"), row(9, "RDW-CV", "17.8", "%"),
		row(10, "RDW-SD", "63.7", "fL"), row(11, "HCT", "29.1", "%"), row(12, "PLT", "235", "10*9/L"),
		row(13, "MPV", "11.0", "fL"), row(14, "PDW", "16.5", ""), row(15, "PCT", "0.258", "%"),
		row(16, "MID#", "0.7", "10*9/L"), row(17, "MID%", "12.5", "%"), row(18, "GRAN#", "2.4", "10*9/L"),
		row(19, "GRAN%", "45.1", "%"), row(20, "PLCC", "83", "10*9/L"), row(21, "PLCR", "35.2", "%"),
	}

	tests := []struct {
		name      string
		rawData   string
		want      []wantLabData
		wantAckID string
		wantErr   bool
	}{
		{
			name:      "documented sample message: 21 results, attributes and histogram skipped",
			rawData:   sampleMessage,
			want:      fullSample,
			wantAckID: "1",
		},
		{
			name:      "segments separated by CR LF",
			rawData:   "MSH|^~\\&|||||20150120161704||ORU^R01|1|P|2.3.1||||||UNICODE\r\n" + "OBR|1||dz-1-19|||20141013101300|20141013125435\r\n" + "OBX|6|NM|6690-2^WBC^LN||5.2|10*9/L|4.0-10.0|N|||F\r\n",
			want:      []wantLabData{row(1, "WBC", "5.2", "10*9/L")},
			wantAckID: "1",
		},
		{
			name:      "research-use marker is removed and the name is trimmed",
			rawData:   headerSample + orderSample + resultResearchUse + resultSpacedName,
			want:      []wantLabData{row(1, "ALY#", "0.1", "10*9/L"), row(2, "MID #", "0.7", "10*9/L")},
			wantAckID: "1",
		},
		{
			name:      "result without a name uses the code",
			rawData:   headerSample + orderSample + resultNoName,
			want:      []wantLabData{row(1, "789-8", "3.03", "10*12/L")},
			wantAckID: "1",
		},
		{
			name:      "result without a value is skipped",
			rawData:   headerSample + orderSample + resultNoValue + resultWBC,
			want:      []wantLabData{row(1, "WBC", "5.2", "10*9/L")},
			wantAckID: "1",
		},
		{
			name:      "message with only attributes and histogram is acknowledged without lab data",
			rawData:   headerSample + patient + orderSample + sampleAttributes + histogram,
			want:      nil,
			wantAckID: "1",
		},
		{
			name:      "attributes without a sample ID are no error",
			rawData:   headerSample + orderNoSampleID + sampleAttributes,
			want:      nil,
			wantAckID: "1",
		},
		{
			name:      "QC message is acknowledged but not stored",
			rawData:   headerQC + orderQC + resultQCLevel + resultWBC,
			want:      nil,
			wantAckID: "7",
		},
		{
			name:      "work-list query is ignored without an ACK",
			rawData:   headerQuery + queryOrder,
			want:      nil,
			wantAckID: "",
		},
		{
			name:    "result without a sample ID",
			rawData: headerSample + orderNoSampleID + resultWBC,
			wantErr: true,
		},
		{
			name:    "result without an OBR segment",
			rawData: headerSample + resultWBC,
			wantErr: true,
		},
		{
			name:    "result without an analysis time",
			rawData: headerSample + orderNoDate + resultWBC,
			wantErr: true,
		},
		{
			name:    "unparseable analysis time",
			rawData: headerSample + orderBadDate + resultWBC,
			wantErr: true,
		},
		{
			name:    "no control ID",
			rawData: headerNoControlID + orderSample + resultWBC,
			wantErr: true,
		},
		{
			name:    "no MSH segment",
			rawData: orderSample + resultWBC,
			wantErr: true,
		},
		{
			name:    "empty message",
			rawData: "",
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
			if tt.wantErr || tt.wantAckID == "" {
				if additionalData != nil {
					t.Errorf("additional data = %v, want none: the message must not be acknowledged", additionalData)
				}
				if len(labDatas) != 0 {
					t.Errorf("got %d lab datas, want none", len(labDatas))
				}
				return
			}

			ackMsg, _ := additionalData[ackDataKey].(string)
			if wantAckEnd := "\rMSA|AA|" + tt.wantAckID + "\r\x1c\r"; len(ackMsg) < len(wantAckEnd) || ackMsg[len(ackMsg)-len(wantAckEnd):] != wantAckEnd {
				t.Errorf("ACK = %q, want it to end with %q", ackMsg, wantAckEnd)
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

func TestIsAnalysisResult(t *testing.T) {
	tests := []struct {
		name   string
		result string
		want   bool
	}{
		{name: "LOINC parameter", result: "OBX|6|NM|6690-2^WBC^LN||5.2|10*9/L", want: true},
		{name: "Mindray parameter", result: "OBX|20|NM|10002^PCT^99MRC||0.258|%", want: true},
		{name: "unknown numeric item is kept", result: "OBX|20|NM|99999^NEW^99MRC||1", want: true},
		{name: "age", result: "OBX|4|NM|30525-0^Age^LN||32|yr", want: false},
		{name: "histogram metadata", result: "OBX|27|NM|15004^WBC Histogram. Meta Length^99MRC||1", want: false},
		{name: "histogram data", result: "OBX|33|ED|15000^WBC Histogram. Binary^99MRC||^Application^Octer-stream^Base64^AAAA", want: false},
		{name: "enumerated attribute", result: "OBX|1|IS|08001^Take Mode^99MRC||O", want: false},
		{name: "text attribute", result: "OBX|5|ST|01001^Remark^99MRC||beizhu", want: false},
		{name: "LOINC code that starts like a histogram code", result: "OBX|9|NM|1500-1^X^LN||3", want: true},
		{name: "segment without fields", result: "OBX", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isAnalysisResult(splitSegments(tt.result)[0])
			if got != tt.want {
				t.Errorf("isAnalysisResult() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildACK(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 20, 30, 0, time.UTC)

	tests := []struct {
		name    string
		header  string
		want    string
		wantErr bool
	}{
		{
			name:   "sample message",
			header: headerSample,
			want:   "\x0bMSH|^~\\&|LIS||||20261222102030||ACK^R01|1|P|2.3.1||||||UNICODE\rMSA|AA|1\r\x1c\r",
		},
		{
			name:   "QC message keeps the processing ID Q",
			header: headerQC,
			want:   "\x0bMSH|^~\\&|LIS||||20261222102030||ACK^R01|7|Q|2.3.1||||||UNICODE\rMSA|AA|7\r\x1c\r",
		},
		{
			name:   "short header gets the default version and character set",
			header: "MSH|^~\\&|||||20150120161704||ORU^R01|12|P\r",
			want:   "\x0bMSH|^~\\&|LIS||||20261222102030||ACK^R01|12|P|2.3.1||||||UNICODE\rMSA|AA|12\r\x1c\r",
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

func TestDataToBeReplacedDropsHeartbeat(t *testing.T) {
	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	replacements := d.DataToBeReplaced()
	replacement, ok := replacements["\x02"]
	if !ok || replacement != "" || len(replacements) != 1 {
		t.Errorf("DataToBeReplaced() = %q, want only the heartbeat byte replaced by nothing", replacements)
	}
}

func TestIsKeepAlive(t *testing.T) {
	tests := []struct {
		name string
		msg  string
		want bool
	}{
		{name: "one heartbeat", msg: "\x02", want: true},
		{name: "several heartbeats in one read", msg: "\x02\x02\x02", want: true},
		{name: "empty read", msg: "", want: false},
		{name: "message", msg: "\x0b" + headerSample + "\x1c\r", want: false},
		{name: "heartbeat followed by a message", msg: "\x02\x0b" + headerSample + "\x1c\r", want: false},
		{name: "message part followed by a heartbeat", msg: "OBX|6|NM\x02", want: false},
		{name: "other control byte", msg: "\x06", want: false},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := d.IsKeepAlive(tt.msg); got != tt.want {
				t.Errorf("IsKeepAlive(%q) = %v, want %v", tt.msg, got, tt.want)
			}
		})
	}
}

func TestPostUnmarshalActions(t *testing.T) {
	const ackMsg = "\x0bMSH|^~\\&|LIS||||20261222102030||ACK^R01|1|P|2.3.1||||||UNICODE\rMSA|AA|1\r\x1c\r"

	tests := []struct {
		name  string
		data  map[string]interface{}
		calls int
		want  string
	}{
		{name: "ACK is sent once for a message with 21 results", data: map[string]interface{}{ackDataKey: ackMsg}, calls: 21, want: ackMsg},
		{name: "no ACK in the data", data: map[string]interface{}{}, calls: 1, want: ""},
		{name: "no data (failed or ignored message)", data: nil, calls: 1, want: ""},
	}

	d := NewDriver(&log.Logger{Disabled: true}, nil, nil)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverConn, analyzerConn := net.Pipe()
			received := make(chan string)
			go func() {
				sent, _ := io.ReadAll(analyzerConn)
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
