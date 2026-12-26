# its-simulators

Simulated roadside equipment, for testing software that talks to the real thing. Each simulator is one program without
anything to install. It speaks the equipment's own protocol, and has a web page that shows what it does and where you can
break it.

| Program | Simulates | Standard | Port | Page |
| --- | --- | --- | --- | --- |
| [`smsign`](cmd/smsign/README.md) | dynamic message sign | NTCIP 1203 v1, v2 | UDP 1161 | http://localhost:8203 |
| [`smess`](cmd/smess/README.md) | road weather station | NTCIP 1204 v1 to v4 | UDP 11204 | http://localhost:8224 |
| [`smsignal`](cmd/smsignal/README.md) | traffic signal controller, field master | NTCIP 1202 v1, v2; 1211; 1210 | UDP 1165 | http://localhost:8225 |
| [`smtraffic`](cmd/smtraffic/README.md) | vehicle detector, counting station, ramp meter | NTCIP 1209, 1206, 1207 | UDP 1171, 1172, 1173 | http://localhost:8211, 8212, 8213 |
| [`smlight`](cmd/smlight/README.md) | street lighting controller | NTCIP 1213 v2, v3 | UDP 1261 | http://localhost:8205 |
| [`smrsu`](cmd/smrsu/README.md) | roadside unit (management only) | NTCIP 1218 v1, v1A | UDP 1271 | http://localhost:8206 |
| [`smcam`](cmd/smcam/README.md) | fixed or pan-tilt-zoom camera | ONVIF, RTSP | TCP 8081, 8554 | http://localhost:8215 |

They follow the published standards strictly, but none is a certified reference, and none has been compared with real
equipment yet.

## Get one

Every release has a separate download for each simulator, for Windows, Linux and macOS (Apple silicon), such as
`smsign-windows-amd64.zip`. Unpack it and start the program.

To build one yourself you need [Go](https://go.dev/dl/) 1.25 or later:

```sh
go build ./cmd/smsign      # one simulator
tools/package.sh           # the downloads of all of them, in dist/
```

Pushing a tag such as `v0.1.0` tests everything and publishes a release with the downloads.

## Inside

`cmd/` has the programs, and `sim/` the equipment they simulate. The packages in `sim/` can be used in tests of other Go
programs:

```go
sign, err := dmssim.New(dmssim.Config{Version: 2})
go sign.Serve(ctx, conn) // conn is a UDP socket
```

| Package | |
| --- | --- |
| `sim/dmssim` | message sign |
| `sim/esssim` | road weather station |
| `sim/ascsim`, `sim/ssmsim` | signal controller, field master |
| `sim/trafficsim` | detector, counting station, ramp meter |
| `sim/elmssim`, `sim/rsusim` | lighting controller, roadside unit |
| `sim/camsim` | camera |
| `sim/simagent`, `sim/snmpsim` | the SNMP agents that some of them share |

`go test ./...` tests them all. With `NTCIP_MIBS` naming a folder with the published MIB files, it also compares the
objects of `smtraffic` with those.

Do not share code between this repository and the programs that are tested against it, such as
[SignalsMesh](https://github.com/K0I05/signalsmesh) and [its-exercisers](https://github.com/K0I05/its-exercisers).
Otherwise a mistake in reading a standard would be in both, and no test would show it.

The simulators come from SignalsMesh, where their history up to December 2026 is.

The programs are under the Apache License 2.0. The standards themselves are at [ntcip.org](https://www.ntcip.org).
