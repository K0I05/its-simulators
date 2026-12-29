# its-simulators

Simulated roadside and industrial equipment, for testing software that talks to the real thing. Each simulator is one program without
anything to install. It speaks the equipment's own protocol, and has a web page that shows what it does and where you can
break it.

| [Message sign](cmd/smsign/README.md) | [Weather station](cmd/smess/README.md) |
| --- | --- |
| [![A simulated message sign that shows ROAD WORK, NEXT 5 KM](cmd/smsign/images/page.png)](cmd/smsign/README.md) | [![A simulated weather station in snow](cmd/smess/images/page.png)](cmd/smess/README.md) |
| **[Signal controller](cmd/smsignal/README.md)** | **[Ramp meter, detector, counting station](cmd/smtraffic/README.md)** |
| [![A simulated intersection with its two rings](cmd/smsignal/images/page.png)](cmd/smsignal/README.md) | [![A simulated ramp meter that holds traffic back](cmd/smtraffic/images/ramp.png)](cmd/smtraffic/README.md) |
| **[Street lighting](cmd/smlight/README.md)** | **[Roadside unit](cmd/smrsu/README.md)** |
| [![A simulated street with some failed lights](cmd/smlight/images/page.png)](cmd/smlight/README.md) | [![A simulated roadside unit that sends to vehicles](cmd/smrsu/images/page.png)](cmd/smrsu/README.md) |
| **[Camera](cmd/smcam/README.md)** | **[PLC](cmd/smplc/README.md)** |
| [![A simulated camera above a highway](cmd/smcam/images/page.png)](cmd/smcam/README.md) | [![A simulated PLC that holds the level of a tank](cmd/smplc/images/page.png)](cmd/smplc/README.md) |
| **[RTU](cmd/smrtu/README.md)** | **[Visibility and present weather sensor](cmd/smpwx/README.md)** |
| [![A simulated RTU at a pumping station without mains power](cmd/smrtu/images/page.png)](cmd/smrtu/README.md) | [![A simulated visibility sensor beside a road in freezing fog](cmd/smpwx/images/page.png)](cmd/smpwx/README.md) |

## The simulators

| Program | Simulates | Standard | Port | Page |
| --- | --- | --- | --- | --- |
| [`smsign`](cmd/smsign/README.md) | dynamic message sign | NTCIP 1203 v1, v2 | UDP 1161 | http://localhost:8203 |
| [`smess`](cmd/smess/README.md) | road weather station | NTCIP 1204 v1 to v4 | UDP 11204 | http://localhost:8224 |
| [`smsignal`](cmd/smsignal/README.md) | traffic signal controller, field master | NTCIP 1202 v1, v2; 1211; 1210 | UDP 1165 | http://localhost:8225 |
| [`smtraffic`](cmd/smtraffic/README.md) | vehicle detector, counting station, ramp meter | NTCIP 1209, 1206, 1207 | UDP 1171, 1172, 1173 | http://localhost:8211, 8212, 8213 |
| [`smlight`](cmd/smlight/README.md) | street lighting controller | NTCIP 1213 v2, v3 | UDP 1261 | http://localhost:8205 |
| [`smrsu`](cmd/smrsu/README.md) | roadside unit (management only) | NTCIP 1218 v1, v1A | UDP 1271 | http://localhost:8206 |
| [`smcam`](cmd/smcam/README.md) | fixed or pan-tilt-zoom camera | ONVIF, RTSP | TCP 8081, 8554 | http://localhost:8215 |
| [`smplc`](cmd/smplc/README.md) | PLC by Siemens, Rockwell, Mitsubishi, Omron or Schneider | S7 communication, EtherNet/IP, MC protocol, FINS, Modbus TCP | TCP 1102, 44818, 5007, 9600, 5020 | http://localhost:8250 |
| [`smrtu`](cmd/smrtu/README.md) | RTU of a pumping station | DNP3, Modbus TCP | TCP 20000, 5021 | http://localhost:8260 |
| [`smpwx`](cmd/smpwx/README.md) | visibility and present weather sensor, Campbell Scientific CS125 | the maker's own messages with SYNOP and METAR codes | TCP 4001 | http://localhost:8270 |

They follow the published standards strictly (some PLC protocols have none, and follow what is generally known), but none is a certified reference, and none has been compared with real
equipment yet. Each program's own page says what it covers, what it leaves out, and what every option does.

## What they have in common

- **Nothing to install:** one file, for Windows, Linux or macOS.
- **A live page:** what the equipment does, and each request it gets, with the names of the objects and not only their numbers.
- **Faults on demand:** failed parts, lost power, a silent network, lost or late requests.
- **A clock you can move** (all but the camera and the visibility sensor), so that you need not wait for a schedule, a time limit or a certificate to end.
- **The versions that are out there:** older versions of a standard have nothing of the newer ones, as in the field.
- **Many at once:** `-count 200` starts two hundred of them on ports one after another.
- **Closed by default:** the page answers only on your own computer.

## Get one

Every release has a separate download for each simulator, for Windows, Linux and macOS (Apple silicon), such as
`smsign-windows-amd64.zip`. Unpack it and start the program.

To build one yourself you need [Go](https://go.dev/dl/) 1.25 or later:

```sh
go build ./cmd/smsign      # one simulator
tools/package.sh           # the downloads of all of them, in dist/
```

Pushing a tag such as `v0.1.0` tests everything and publishes a release with the downloads.

### First steps

1. Start `smsign`, or `.\smsign.exe` in PowerShell on Windows, and open http://localhost:8203.
2. Turn on **Switch on local**, type `[jp3]ROAD WORK[nl]AHEAD` and press **Show**. The sign shows it.
3. Turn the switch off again and point your software at UDP port 1161, community `public`. Its requests appear at the bottom of the page.
4. Break something, such as **Answers the network**, and see what your software makes of it.

### Break things from a script

The buttons on the pages send small JSON requests, which a test can send too. This opens the cabinet door of the first sign
and cuts its network, then reads its state:

```sh
curl -X POST http://localhost:8203/api/signs/1/actions -d '{"do": "door", "on": true}'
curl -X POST http://localhost:8203/api/signs/1/actions -d '{"do": "communications", "on": false}'
curl http://localhost:8203/api/signs/1
```

| Simulator | Path |
| --- | --- |
| `smsign` | `/api/signs/1` |
| `smess` | `/api/stations/1` |
| `smsignal` | `/api/controllers/1` |
| `smtraffic`, `smlight`, `smrsu`, `smplc`, `smrtu`, `smpwx` | `/api/devices/1` |
| `smcam` | `/api/cameras/1` |

The browser's developer tools show what each button sends. These requests belong to the pages and may change with them.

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
| `sim/plcsim`, `sim/rtusim` | PLC, RTU |
| `sim/plantsim` | the tank, the program and the page that both have |
| `sim/pwxsim` | visibility and present weather sensor |
| `sim/simagent`, `sim/snmpsim` | the SNMP agents that some of them share |

`go test ./...` tests them all. With `NTCIP_MIBS` naming a folder with the published MIB files, it also compares the
objects of `smtraffic` with those.

Do not share code between this repository and the programs that are tested against it, such as
[SignalsMesh](https://github.com/K0I05/signalsmesh) and [its-exercisers](https://github.com/K0I05/its-exercisers).
Otherwise a mistake in reading a standard would be in both, and no test would show it.

The simulators come from SignalsMesh, where their history up to December 2026 is.

The programs are under the Apache License 2.0. The standards themselves are at [ntcip.org](https://www.ntcip.org).
