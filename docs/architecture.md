# Architecture

Doctra LIS middleware sits between laboratory analyzers and the Doctra LIS (a 1C system).
It is a Go application with two Cobra commands (`cmd/`):

- **device server** (`app/device_server.go`): talks to analyzers over TCP. It listens for analyzers
  that connect to it and connects out to analyzers that act as a TCP server
  (see [Outbound connections](#outbound-connections)).
- **api server** (`app/api_server.go`): a Fiber HTTP API over the stored data (devices, device models, raw data, lab data, users).

Both share the same GORM store (`store/`) and config files in `config/*.json`.

## Device server flow

```
analyzer  --TCP-->  tcp.TCP  --RcvData-->  app.manageMessage  -->  driver.Driver  -->  store
                                                                      |
                                                                      +--> services.DeviceQueryService --HTTP--> LIS query host
```

1. `tcp.AcceptConnections` accepts a socket per analyzer and starts `ReadMessages` for it.
   Each read is pushed on `RcvChannel`; a `sync.WaitGroup` per connection blocks the next read
   until the message has been fully processed, so a driver may read from the socket itself
   (for example to wait for an ACK) without racing the reader.
2. `app.manageMessage` looks the device up by its IP (`devices.net_address`), creates the driver
   named by the device model (`driver.NewDriver`), and calls `processDeviceMessage`. Every read is
   logged (`received a message from <ip>`, then the data), except a read that is only keep-alive
   data: a driver may implement the optional `driver.KeepAliveDetector` to mark such reads
   (the Mindray BC-30s heartbeat).
3. `processDeviceMessage` strips characters listed by `Driver.DataToBeReplaced`, answers ACKs,
   and uses `driver.GetRawDatas` to accumulate frames between the driver's start and end
   strings (ENQ/EOT for ASTM). Partial data is kept per connection in `tcp.PrevData`.
4. A complete raw message is stored in `raw_data`, then `Driver.Unmarshal` turns it into
   `lab_data` rows (barcode, param, result, unit, completed date).
5. `Driver.PostUnmarshalActions` runs afterwards. For ASTM drivers this is where a device
   **query** (Q record) is answered; see [astm-query.md](astm-query.md). For HL7 drivers this is
   where the HL7 ACK is sent.

## Outbound connections

Most analyzers connect to the device server. Some are the server side of the link and wait for the
LIS to connect (for example the Mindray BC-30s). Who opens the connection is set per device:

| `devices.net_port` | Meaning |
|---|---|
| empty (default) | The analyzer connects to the device server and is recognised by its IP (`net_address`). |
| filled | The device server connects to `net_address:net_port`. |

`app.ConnectOutboundDevices` (`app/device_outbound.go`) runs next to the accept loop. Every 10 s
(`outboundRescanInterval`) it loads the devices with a port (`DeviceStore.GetOutbound`) and starts
`tcp.DialAndRead` for each one that has no connection being served. That single loop covers the
first connection, reconnecting after the link drops or the analyzer restarts, and devices added or
changed while the server runs (no restart needed).

`tcp.DialAndRead` registers the dialed connection under the device's `net_address`, the same key
an accepted connection gets, and then runs the same `ReadMessages` loop. From there on the flow
above is identical for both directions.

- A connection attempt times out after 5 s (`dialTimeout`). A device that cannot be reached is
  dialed again at every rescan and logged once per outage, not on every retry.
- After a connection that was opened and then closed, the next attempt waits (`recordClose`,
  `reconnectDelay`). The pause starts at 10 s and doubles each time the device closes the
  connection within 30 s (`stableConnectionAge`): 20 s, 40 s, 80 s, 160 s, then 5 min
  (`maxReconnectDelay`). It starts over after a connection that lasted 30 s or more. The rescan
  runs every 10 s, so an attempt can be up to 10 s later than the pause. Each close is logged as
  `the connection to <address> lasted <time>, next attempt in <pause>`.
  The reason is the Mindray BC-30s: it closes a connection that is opened too soon after the
  previous one, so a fixed 10 s retry never got through (see [devices-medhouse.md](devices-medhouse.md)).
- `net_address` must be the address the analyzer is reached at; one device per address.
- `tcp.TCP.Conns` is guarded by a mutex; use `GetConn` to read it.

## Drivers

`driver/driver.go` defines the `Driver` interface and the registry of names
(`hl7_231`, `hl7_wondfo_finecare_fs114`, `hl7_mindray_bc30s`, `astm`, `astm_E1394-97`, `astm_wondfo_accre_8`,
`astm_erba_ec90`, `text_*` including `text_dri_chem_nx600` and `text_coatron_m1`). Each driver lives in its own
package with `<name>.go` (protocol handling) and `<name>_unmarshal.go` (parsing). Driver names are
normalized (lowercase, punctuation removed) before lookup.

Device-specific drivers exist where an analyzer deviates from the generic protocol; the JC lab
analyzers are described in [devices-jc.md](devices-jc.md) and the MedHouse lab analyzers in
[devices-medhouse.md](devices-medhouse.md).

## Query service

`services/deviceQuery.go` posts `{"barcode", "hardware_sn"}` to `DBSettings.QueryHost`
(`config/db_config.json`) and expects `{"indicators":[{"indicator": ...}]}`. A 2xx response
with a non-JSON content type is treated as an error; an empty indicator list is logged at
warn level with the request, status, content type and raw body so misconfiguration is visible.

## Storage

GORM with AutoMigrate on startup (`store/*.go`). Supported DB drivers: PostgreSQL, MySQL,
SQL Server (`DBSettings.DriverName`).

## Logging

`log/log.go` wraps zerolog; output and format come from `config/log_config.json`.
