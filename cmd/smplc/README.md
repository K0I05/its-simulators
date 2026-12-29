# smplc: a simulated PLC

A programmable logic controller (PLC) of the make you choose, for testing software that reads and writes it. It runs a
small process, a tank with two pumps and a level control loop, and has a web page where you change the process, break
things and see each request.

![The page of smplc. Water flows into a tank, one pump runs, and the loop holds the level with the valve behind the pumps.](images/page.png)

## Features

- **Six PLCs in one program:** Siemens S7, Rockwell Logix, Mitsubishi MELSEC, Omron CJ and NJ, and Schneider Modicon.
- **The memory of each make:** its own addresses, byte order, word order and strings, and the counts of its analog cards.
- **A process that reacts:** switch off a pump and the tank fills; change the setpoint and the valve moves.
- **A program that wins:** a write to a value that the program calculates succeeds and is gone at once, as in a real PLC.
- **Faults on demand:** a stopped program, protected memory, a broken 4-20 mA wire, a tripped pump, slow or lost answers, no connection left.
- **Many at once:** `-count 500` starts five hundred PLCs in one program.

## Start

```sh
smplc                          # Siemens S7: TCP port 1102, the page on http://localhost:8250
smplc -make rockwell           # Rockwell Logix, EtherNet/IP: 44818
smplc -make mitsubishi         # Mitsubishi MELSEC, MC protocol 3E and 4E: 5007; add -ascii for ASCII
smplc -make omron              # Omron CJ, FINS: 9600
smplc -make omron-nj           # Omron NJ, EtherNet/IP: 44818
smplc -make schneider          # Schneider Modicon, Modbus TCP: 5020
smplc -make omron -web localhost:8251    # a second one beside the first needs another page
```

Ctrl+C stops it. On Windows the program is `smplc.exe`; in PowerShell, start it as `.\smplc.exe`. The first time, Windows
may ask whether it may use the network. Say no if only software on the same computer uses it.

A real S7 uses port 102 and Modbus port 502. These need special rights on Linux, so the simulator has others. If your software
can't change the port, use `-listen :102`.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the PLC.
> The PLC's own port answers the whole network, without a password, as these protocols do. `-listen` limits it, such as
> `-listen 127.0.0.1:1102`.

## What is where

The page lists every value with its address. The main ones:

| Value | Type | Siemens | Rockwell, Omron NJ | Mitsubishi | Omron CJ | Schneider |
| --- | --- | --- | --- | --- | --- | --- |
| Level, % | REAL | DB1.DBD0 | `Level` | D0 | D0 | %MW0 |
| Liters pumped | DINT | DB1.DBD28 | `FlowTotal` | D10 | D10 | %MW10 |
| Level, count of the input card | INT | DB1.DBW32, IW64 | `LevelRaw` | D12 | D12 | %MW12 |
| Cubic meters pumped | LREAL | DB1.DBB86 | `FlowExact` | D22 | D22 | %MW22 |
| The same in BCD | DWORD | DB1.DBD94 | `FlowBCD` (NJ only) | D26 | D26 | %MW26 |
| **Level setpoint, %** | REAL | DB1.DBD4 | `LevelSetpoint` | D100 | D100 | %MW100 |
| **Valve, %, in manual** | REAL | DB1.DBD24 | `ValveOutput` | D102 | D102 | %MW102 |
| **Name** | STRING | DB1.DBB48 | `Name` | D110 | D110 | %MW110 |
| **1,000 values for long reads** | DINT | DB2.DBD0 | `Recipe` | D1000 | D1000 | %MW1000 |
| **Loop in automatic** | BOOL | DB1.DBX44.0 | `Auto` | M0 | W0.00 | %M0 |
| **Pump 1 shall run** | BOOL | DB1.DBX44.1 | `Pump1Run` | M1 | W0.01 | %M1 |
| Pump 1 runs | BOOL | DB1.DBX46.0, I0.0 | `Pump1Running` | M16, X10 | W1.00 | %M16 |

The ones in bold can be set with effect. The program limits the setpoint to 0 to 100.

| Make | Byte order | Count at 4 and 20 mA | With a broken wire |
| --- | --- | --- | --- |
| Siemens | most significant byte first | 0 and 27648 | 32767 |
| Rockwell | least significant byte first | 6240 and 31200 | 0 |
| Mitsubishi | least significant byte first | 0 and 4000 | -1000 |
| Omron CJ | low word first | 0 and 4000 | -200 |
| Omron NJ | least significant byte first | 0 and 8000 | -400 |
| Schneider | low word first; strings with the bytes of each word exchanged | 0 and 10000 | -10000 |

The counts are those of common cards. What a real one counts depends on the card and its settings, and so does the count with a
broken wire: here, except for Siemens, it is simply below the range.

Only the Logix PLC has the structures `Pumps[0]` and `Pumps[1]` (`Run`, `Running`, `Fault`, `Hours`, `Starts`), the BOOL
array `Alarms` and the program tag `Program:MainProgram.Beat`. The NJ has none of these.

## The requests

![The list of requests on the page: reads and writes with the names of the tags, and one that failed.](images/requests.png)

| Make | Covers |
| --- | --- |
| Siemens | S7 communication over ISO on TCP: Read Var and Write Var in DB, I, Q and M, up to 20 items and messages of 480 bytes; system status lists 0011, 001C, 0131 and 0424; the clock. Rack 0, `-slot` 1 |
| Rockwell | CIP over EtherNet/IP: read, write and read-modify-write of tags, in fragments too, several services in one packet, the tag list and templates; connected (small and large) and unconnected, with or without a route to `-slot` 0 |
| Mitsubishi | 3E and 4E frames over TCP and UDP: batch and random reads and writes in words and bits of D, W, R, ZR, SD, M, X, Y, B, L and SM; the CPU's type; loopback. The iQ-R's longer addresses work too |
| Omron CJ | FINS over TCP and UDP: reads, writes and fills in words and bits of CIO, W, H, A and D; multiple reads; model, status and clock |
| Omron NJ | CIP over EtherNet/IP: read and write of variables, whole or in parts. A BOOL takes 2 bytes |
| Schneider | Modbus functions 1 to 6, 15, 16, 22, 23 and the device's identity |

**Left out:** loading or changing programs, starting and stopping the CPU over the network, passwords and encryption, the names
of optimized S7 blocks, cyclic data (I/O connections, PROFINET), the NJ's list of variables, and FINS over a network of several nodes.

It has been checked with these public clients, which share no code with it: python-snap7, pycomm3, pylogix, cpppo,
pymcprotocol, fins, aphyt and pymodbus. It has **not** been compared with real PLCs.

## Break it

![A simulated Mitsubishi PLC with a tripped pump and a broken wire: the transmitter's current is 0 mA.](images/broken.png)

| Try this | To see whether your software |
| --- | --- |
| **Level transmitter's wire broken** | tells a failed sensor from an empty tank |
| **Pump 1 jammed** | raises the fault, and does not take it as gone after a reset |
| Untick **Program runs** | notices that the values stand still, though the PLC answers. `Heartbeat` stops |
| **Refuses writes** | says that a write failed |
| Write to `Level` | notices that a write that succeeded had no effect |
| Untick **Permits PUT/GET** (Siemens) | explains error 8104 |
| **Slow to answer**, longer than your time limit | does not take the late answer for that of the next request |
| Set **Connections** to 0 and **Cut off** | tries again at a decent pace, and goes on when it is let in |

A script can do the same:

```sh
curl -X POST http://localhost:8250/api/devices/1/actions -d '{"do": "wire", "on": true}'
curl -X POST http://localhost:8250/api/devices/1/actions -d '{"do": "delay", "value": 8000}'
```

## Options

| Option | What it does |
| --- | --- |
| `-ascii` | A mitsubishi that talks ASCII instead of binary |
| `-count` | How many PLCs, on ports one after another (default 1) |
| `-listen` | Address to answer on (default the port of the make: 1102, 44818, 5007, 9600, 44818 or 5020) |
| `-make` | Make of the PLC: siemens, rockwell, mitsubishi, omron, omron-nj, schneider (default "siemens") |
| `-slot` | Slot of the CPU, for siemens (default 1) and rockwell (default 0) |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the PLC (default "localhost:8250") |

The names of makes and products belong to their owners, who have nothing to do with this program.
