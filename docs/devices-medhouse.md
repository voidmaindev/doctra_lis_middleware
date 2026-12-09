# MedHouse lab analyzers

How each analyzer at the MedHouse lab talks to the device server, and which driver to set on its
device model. Captures of real sessions were used to build and test the drivers.

| Analyzer | Driver (device model) | Protocol |
|---|---|---|
| TECO Coatron M1 | `text_coatron_m1` | Printer-mode plain text over a serial-to-Ethernet converter |

Every analyzer must also exist as a device whose `net_address` is the analyzer's IP (for the
Coatron M1: the IP of its serial-to-Ethernet converter); otherwise the device server logs
`failed to get a device by network address` and drops the message.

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
