# MedHouse lab analyzers

How each analyzer at the MedHouse lab talks to the device server, and which driver to set on its
device model. Captures of real sessions were used to build and test the drivers, except for the
Mindray BC-30s, which is built from Mindray's protocol document (no capture exists yet).

| Analyzer | Driver (device model) | Protocol |
|---|---|---|
| TECO Coatron M1 | `text_coatron_m1` | Printer-mode plain text over a serial-to-Ethernet converter |
| Erba Mannheim EC90 | `astm_erba_ec90` | ASTM frames (`ENQ`…`EOT`) carrying `P` / `OBR` / `OBX` records |
| Wondfo Finecare FIA Meter II Plus SE (FS-114) | `hl7_wondfo_finecare_fs114` | HL7 2.4 `ORU^R01` over MLLP, answered with an HL7 ACK |
| Mindray BC-30s | `hl7_mindray_bc30s` | HL7 2.3.1 `ORU^R01` over MLLP, answered with an HL7 ACK. **The device server connects to the analyzer.** |

Every analyzer must also exist as a device whose `net_address` is the analyzer's IP (for the
Coatron M1: the IP of its serial-to-Ethernet converter); otherwise the device server logs
`failed to get a device by network address` and drops the message.

The first three analyzers open the TCP connection to the device server themselves and push their
results; their devices have an empty `net_port`. The BC-30s is the server side of its link, so its
device needs `net_port` as well (see [architecture.md](architecture.md#outbound-connections)).

## TECO Coatron M1 — `text_coatron_m1`

Package `driver/driver_text_coatron_m1`. Reference: TECO "Coatron M1" operation manual
(C1.20 Rev. 12/13), chapter 14.6 "Interface RS 232".

### Wire format

The analyzer only has a one-way RS-232 port (2400 baud, 8 data bits, 1 stop bit, no parity). A
serial-to-Ethernet converter connects to the device server as a TCP client and forwards the bytes.
In printer mode the analyzer sends the text it would print, one block per result:

```
01 PT:    24.1 s<LF>
          %=29<LF>
          I=1.89<LF>
<LF>
<LF>
```

- Lines end with `LF` only. There are no control characters and no checksum, and the analyzer
  cannot receive anything, so the driver sends nothing back.
- A block is complete at the first empty line. If the converter delivers the trailing line feeds
  in separate reads, the block is only handed over when the next block ends; both are then parsed
  from one raw data.
- The clotting time may be on the header line (as captured) or on the next line (as printed in
  the manual). Calculated values are printed with or without spaces around `=`.

### Field mapping

| `lab_data` | Source |
|---|---|
| `barcode` | the 2-digit result number at the start of the header line, as sent (`01`) |
| `param` | the test name for the measured value (`PT`); `<test> %` for the `%=` line (`PT %`); `<test> INR` for the `I=` line (`PT INR`); `<test> <label>` for any other `<label>=` line |
| `result` | the value as sent |
| `unit` | the text after the measured value (`s`); `%` for the `%=` line; empty otherwise |
| `completed_date` | time of receipt (the analyzer sends no date or time) |
| `index` | position of the value within its block, starting at 1 |

Blocks that give no lab data and no error (the raw data is still stored):

- a block without a `NN TEST:` header, such as the `MEAN:` block of a double determination;
- a measurement without a detected clot, printed as `+++.+ s`. A calculated value printed as
  `+++` is skipped on its own.

With double determination switched on, both runs arrive under the same result number and the mean
is not stored; use single determination.

### Analyzer-side setup

- Service menu: `DATA -> RS232` = `NO` (printer mode). The LIS mode (`YES`, "TECAM SMART", TAB
  separated lines plus curve data) is **not** supported: the manual describes two different
  layouts for it and no capture exists.
- Serial-to-Ethernet converter: 2400 8N1, TCP client mode, server IP and port of the device server.
- The result number is the only identifier the analyzer sends. The operator must set it (UP/DOWN
  keys before the measurement) to the number under which the LIS expects the result.
- `%` and `INR` are only sent when the calibration data of the test is entered on the analyzer.
- Only `PT` output was captured. Other tests are parsed by the same rules but were not seen on a
  real analyzer.

## Erba Mannheim EC90 — `astm_erba_ec90`

Package `driver/driver_astm_erba_ec90`. No vendor protocol document was available; the driver is
built from a captured session. The analyzer only uploads results; it never queries the host.

### Wire format

The analyzer connects over TCP and sends one block per sample, one frame per read, waiting for an
`ACK` after each:

```
<ENQ>
H|\^&|EC90|04766|A.2|202607171450<ETX>93<CR><LF>
<STX>2P|1|00002003||||||||||||||<ETX>FB<CR><LF>
<STX>3OBR|1|00002003|Cocxalashvili levan|Service||||||||||<ETX>E8<CR><LF>
<STX>4OBX|1|00002003|TYPE|Na|145.2|mmol/l|17||||202607171358|<ETX>B3<CR><LF>
<STX>5OBX|2|00002003|TYPE|K|5.72|mmol/l|17||||202607171358|<ETX>23<CR><LF>
<STX>6OBX|3|00002003|TYPE|iCa|1.41|mmol/l|17||||202607171358|<ETX>DF<CR><LF>
<STX>7OBX|4|00002003|TYPE|Cl|107.3|mmol/l|17||||202607171358|<ETX>B8<CR><LF>
<STX>0L|1<ETX>2C<CR><LF>
<EOT>
```

Deviations from ASTM that the generic `astm` drivers cannot handle:

- The framing is ASTM E1381, but the records are not ASTM E1394: after `H` and `P` come `OBR` and
  `OBX` records (HL7 segment names) instead of `O` and `R`. The `astm` driver fails on them with
  `index out of range`.
- The header frame is sent without `STX` and frame number, and records have no `CR` before `ETX`.
  Checksums are therefore not verified.
- The analyzer sometimes sends `ENQ` twice; the second one ends up inside the raw data and is
  dropped while parsing.
- The driver answers every received chunk with a single `ACK`.

### Field mapping

Fields are counted from 0 after splitting a record on `|` (field 0 is the record name).

| `lab_data` | Source |
|---|---|
| `barcode` | `OBX` field 2, the sample number exactly as sent (`00002003`); `P` field 2 when it is empty |
| `param` | `OBX` field 4 (`Na`, `K`, `iCa`, `Cl`) |
| `result` | `OBX` field 5 |
| `unit` | `OBX` field 6 |
| `completed_date` | `OBX` field 11, `YYYYMMDDHHMM` (`YYYYMMDDHHMMSS` is accepted too) |
| `index` | position of the result within its sample, starting at 1 |

`OBX` field 7 (`0` or `17`, an undocumented flag that seems to mark out-of-range values) and the
patient name in `OBR` are not stored. A result without an analyte or a value is skipped. A result
without any sample number, or with an unparseable date, fails the message
(`raw_data.processed = false`).

### Analyzer-side setup

- LIS connection: LAN (TCP), host IP and port of the device server.
- The sample number is the `barcode`: the operator must enter (or scan) the LIS barcode as the
  sample number. Leading zeros are kept as the analyzer sends them.
- Set the analyzer clock. `completed_date` is the analyzer's own measurement time; in the capture
  the clock was more than three months behind.

## Wondfo Finecare FS-114 — `hl7_wondfo_finecare_fs114`

Package `driver/driver_hl7_wondfo_finecare_fs114`. No protocol document for the FS-114 was
available (only the brochure); the driver is built from a captured session. The ACK follows the
example in the Tisenc "ACCRE" LIS interface manual (HL7 chapter), a sibling Wondfo analyzer with
the same HL7 dialect.

### Wire format

The meter connects over TCP and sends one MLLP-framed HL7 2.4 message per test, UTF-8 encoded:

```
<VT>MSH|^~\&|QIAnalyzer|荧光定量分析仪^FS1142405202070^FS-114||^^|20261030154154||ORU^R01^ORU_R01|17909|P|2.4||||0|CHN|Unicode||||<CR>
PID|17910||^^||xafava gulnara|||O|…<CR>
OBR|FS1142405202070_9_20261030120502|F2011BC0D|9||||20261030120502||||||||Serum/Plasma|…<CR>
OBX|FS1142405202070_9_20261030120502_0|NM|0|CRP|5.2|mg/L|0-10.0|CRP^0|||F||5.17718|20261030120502||||||<CR>
OBX|FS1142405202070_9_20261030120502_1|NM|46|hsCRP|>5|mg/L|0-1.0|hsCRP^46|||F||5.17718|20261030120502||||||<CR>
<FS><CR>
```

Why the generic `hl7_231` driver cannot be used:

- OBX-1 is a text ID (`…_0`, `…_1`), not a number, so `hl7_231` fails on the index.
- `hl7_231` takes the barcode from OBR-3, which here is only the running test number of the meter.
- PID-1 is a message counter, OBR-2 looks like the lot of the test card, and OBX-8 repeats the
  item name and code instead of an abnormal flag.

### Acknowledgement

In the capture the meter sent every result again, in batches about once a minute, because it
never received an HL7 ACK. The driver therefore answers each message once, after its first result
has been stored:

```
<VT>MSH|^~\&|LIS||QIAnalyzer|<MSH-4>|<now>||ACK^R01|<MSH-10>|P|2.4||||0|CHN|Unicode<CR>
MSA|AA|<MSH-10>|Message accepted|||0|<CR>
<FS><CR>
```

The processing ID, version and MSH-16…18 are copied from the received message. A message that
fails (see below) is **not** acknowledged, so the meter sends it again. A message without any
result is acknowledged and gives no lab data.

This ACK layout is inferred, not taken from an FS-114 document. If the meter keeps re-sending
results after the driver is switched on, the ACK is what has to be adjusted.

### Field mapping

| `lab_data` | Source |
|---|---|
| `barcode` | the first that is not empty: PID-3 (patient ID, first non-empty component), PID-5 (the name field as typed on the meter), OBR-3 (running test number of the meter) |
| `param` | OBX-4 item name (`TSH`, `Vitamin D`); OBX-3 item code when the name is empty |
| `result` | OBX-5 as sent, including a sign (`<5`, `>5`) |
| `unit` | OBX-6 |
| `completed_date` | OBX-14, otherwise OBR-7, `YYYYMMDDHHMMSS` |
| `index` | position of the result within the message, starting at 1 |

A result without an item or a value is skipped. A message without a control ID (MSH-10), a result
with none of the three identifiers, or an unparseable date fails the message
(`raw_data.processed = false`). The reference range (OBX-7) and the raw value (OBX-13) are not
stored. Quality control runs are not marked by the meter and are stored like patient results.

### Analyzer-side setup

- LIS connection: network (TCP), server IP and port of the device server.
- The meter sends no sample barcode of its own. The operator must enter (or scan) the LIS barcode
  as the patient ID, or type it into the name field; that value becomes `barcode`. A result
  entered with a patient name is stored under that name, and a result without any entry under the
  meter's test number.

## Mindray BC-30s — `hl7_mindray_bc30s`

Package `driver/driver_hl7_mindray_bc30s`. References: Mindray "BC-20S&30S Communication Protocol
V1.0" (network port process, HL7 chapter 4) and the BC-30s operator's manual, chapter 9
"Communication Setup". The driver is built from the protocol document. On site (2026-12-22) the
connection and the heartbeat of a real BC-30s were confirmed; **no result message of a real
BC-30s has been captured yet**, so the first live messages should be checked against this page.

### Connection

The BC-30s does not connect to a LIS. Its communication screen has only the analyzer's own IP
address, subnet mask and gateway, with no LIS address or port; after start-up it waits for the LIS
to connect. The device server therefore opens the connection (`net_port` on the device) and
reconnects by itself when the analyzer is switched off and on again.

Once connected, the analyzer:

- sends the heartbeat byte `0x02` every 3 seconds;
- pushes each result on its own (no request is needed) when "Auto Communicate" is ticked.

The analyzer listens on TCP port **5100** (confirmed on site; neither document names it and the
analyzer has no setting for it).

**Reconnecting needs a pause.** Observed on site: a connection opened shortly after the previous
connection to the analyzer was closed is accepted and closed by the analyzer within a second, and
this repeats for as long as attempts keep coming every 10 s. After 2 minutes without any attempt
the next connection stayed open. A plain test client that sends nothing behaves the same, so this
is the analyzer, not the device server. The device server therefore waits longer after each
connection that is closed right away (20 s, 40 s, 80 s, 160 s, then every 5 min; see
"Outbound connections" in [architecture.md](architecture.md)). After a restart of the device
server, or a network drop, it can take a few minutes until the connection is back. The log shows
`the connection to <ip>:5100 lasted 0s, next attempt in …` meanwhile.

Because of this, do not connect anything else to port 5100 while the device server is running
(port tests such as `Test-NetConnection`, other LIS software, Mindray's data management
software): each such connection can make the analyzer reject the next ones for a while.

### Wire format

One MLLP-framed HL7 2.3.1 message per sample, UTF-8 encoded (sample from the protocol document):

```
<VT>MSH|^~\&|||||20150120161704||ORU^R01|1|P|2.3.1||||||UNICODE<CR>
PID|1||binglihao^^^^MR||^zhangsan||19820123000000|Male<CR>
PV1|1|Zhuyuan|ICU^^chuanghao<CR>
OBR|1||dz-1-19|00001^Automated Count^99MRC||20141013101300|20141013125435|||lisi||||20141013121200||||||||||HM<CR>
OBX|1|IS|08001^Take Mode^99MRC||O||||||F<CR>
OBX|4|NM|30525-0^Age^LN||32|yr|||||F<CR>
OBX|6|NM|6690-2^WBC^LN||5.2|10*9/L|4.0-10.0|N|||F<CR>
OBX|20|NM|10002^PCT^99MRC||0.258|%|0.108-0.282|N|||F<CR>
OBX|27|NM|15004^WBC Histogram. Meta Length^99MRC||1||||||F<CR>
OBX|33|ED|15000^WBC Histogram. Binary^99MRC||^Application^Octer-stream^Base64^AAAA…||||||F<CR>
<FS><CR>
```

The heartbeat byte is removed from everything that is received (`DataToBeReplaced`), so it never
reaches the parser, also when it arrives between two parts of a message. A read that holds nothing
but heartbeat bytes is not written to the log (`IsKeepAlive`); reads with data are logged as for
every other analyzer.

Why the generic `hl7_231` driver is not used: it stores every OBX line (age, remark, histogram
values) as a result, stores QC runs like patient samples, and answers with `ACK` instead of the
`ACK^R01` the protocol asks for.

### Acknowledgement

Each `ORU^R01` is answered once, after its first result has been stored (protocol section 4.6.2):

```
<VT>MSH|^~\&|LIS||||<now>||ACK^R01|<MSH-10>|<MSH-11>|2.3.1||||||UNICODE<CR>
MSA|AA|<MSH-10><CR>
<FS><CR>
```

The processing ID (`P` sample, `Q` QC), version and character set are copied from the received
message. A message that fails (see below) is **not** acknowledged; with "ACK Synchronous
Transmission" ticked the analyzer then sends it again.

### Field mapping

| `lab_data` | Source |
|---|---|
| `barcode` | OBR-3, the sample ID as entered or scanned on the analyzer |
| `param` | OBX-3 name (`WBC`, `LYM#`, `HGB`, …); a leading `*` (research-use parameter) is removed; the code when the name is empty |
| `result` | OBX-5 as sent |
| `unit` | OBX-6 |
| `completed_date` | OBR-7, time of analysis, `YYYYMMDDHHMMSS` |
| `index` | position among the stored results of the message, starting at 1 |

Which OBX lines become results:

- Stored: value type `NM` (the documented sample gives 21 rows, WBC … PLCR).
- Skipped: Take Mode, Blood Mode, Test Mode, Ref Group, Remark (`IS` / `ST`), Age (`30525-0`),
  histogram lines, lengths and totals (`99MRC` codes `15xxx`) and histogram data (`ED`), and any
  result without a value.
- A numeric item the document does not list is stored; this rule comes from the document, not
  from a capture, so check the first real sample.

Other message kinds:

- QC message (MSH-11 = `Q`): acknowledged, **not** stored as lab data. The raw message is kept in
  `raw_data`.
- Anything that is not `ORU` (for example the work-list query `ORM^O01`): ignored, no answer.

A message without an MSH segment or control ID (MSH-10), a result without a sample ID (OBR-3), or
a missing or unparseable analysis time (OBR-7) fails the message (`raw_data.processed = false`).
The reference range (OBX-7), the flags (OBX-8) and the patient data (PID, PV1) are not stored.

### Analyzer-side setup

`Setup > System Setup > Communication` (operator's manual p. 9-4 … 9-6):

- Communication: **Network port comm.**; Network Type: Wired (or Wireless).
- IP Address / Subnet Mask / Default Gateway: a fixed address in the lab network. This is the
  device's `net_address`.
- Comm Protocol: **HL7**.
- **Auto Communicate**: ticked, so every finished sample is sent.
- Results that are already stored on the analyzer: `Table Review`, select the sample(s), tap
  **Comm.**, choose "Selected" (or "All"), then "OK" (operator's manual p. 6-7).
- Histogram transmitted as: **Not to be transmitted**; "Transmit as Print Bitmap Data": unticked.
  The driver skips histogram data anyway, this only keeps the messages small.
- **Auto Fetch Info From LIS**: unticked. Work-list queries are not answered, and the analyzer
  would wait for an answer on every sample.
- ACK Synchronous Transmission: optional. Start unticked; tick it once a result has arrived and
  been acknowledged, so results sent while the link is down are repeated.
- The operator must enter or scan the LIS barcode as the **sample ID**; that value becomes
  `barcode`.

Middleware side: a device with `net_address` = analyzer IP, `net_port` = the analyzer's port, and
a device model whose driver is `hl7_mindray_bc30s`.

### Limits

- No result message of a real BC-30s has been processed yet. Still to confirm on site: that the
  analyzer accepts the ACK in synchronous mode, and the OBX list of this firmware.
- How long the analyzer needs between two connections is not known exactly (more than 10 s,
  not more than 2 minutes in the one test made).
- Results only; patient data is not sent to the analyzer (`ORM^O01` / `ORR^O02`).
