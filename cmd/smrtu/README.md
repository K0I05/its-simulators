# smrtu: a simulated RTU

A remote terminal unit (RTU) at a pumping station, for testing software that collects its data and controls it over DNP3
(IEEE 1815) or Modbus TCP. It keeps events with their times while nobody listens, and has a web page where you change the
station, break things and see each request.

![The page of smrtu with the mains power lost: both pumps stand still, the battery drains, and events wait for the master.](images/page.png)

## Features

- **Events that survive a broken line:** changes wait with their times until the master has confirmed them.
- **Sent without being asked, if you like:** `-unsolicited` sends events by itself once the master allows it.
- **Safe control:** select before operate, with its time limit, or direct; each refusal has its proper status.
- **A clock of its own**, which the master sets, and which you can put wrong.
- **A station that reacts:** the process of [smplc](../smplc/README.md), with a cabinet door, mains power and a battery besides.
- **Many at once:** `-count 500` starts five hundred RTUs in one program.

## Start

```sh
smrtu                      # DNP3 on TCP port 20000, Modbus on 5021, the page on http://localhost:8260
smrtu -unsolicited         # one that sends its events by itself
smrtu -modbus ""           # DNP3 only
```

The RTU has the DNP3 address 10 and answers the master with address 1; `-address` and `-master` change that. Ctrl+C stops it.
On Windows the program is `smrtu.exe`; in PowerShell, start it as `.\smrtu.exe`.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the RTU.
> The DNP3 and Modbus ports answer the whole network, without a password. `-listen` and `-modbus` limit them, such as
> `-listen 127.0.0.1:20000`.

## The points

| DNP3 | Modbus | Points from 0 on | Class |
| --- | --- | --- | --- |
| Binary inputs | discrete inputs | pump 1 runs, pump 2 runs, pump 1 fault, pump 2 fault, high level, low level, sensor fault, automatic, door open, power lost, switched to local | 1 |
| Binary outputs | coils | pump 1, pump 2, automatic, reset of the faults | 2 |
| Counters | input registers from 100 on | liters pumped, starts of pump 1, starts of pump 2 | 3 |
| Analog inputs | input registers from 0 on | level (%), flow in, flow out (L/s), pressure (bar), temperature (°C), valve (%), level transmitter (mA), battery (V) | 2, the transmitter none |
| Analog outputs | holding registers from 0 on | level setpoint (%), valve in manual (%) | 2, the valve none |

In Modbus a number takes two registers, the high word first: analog values as REAL, counters as whole numbers.

An analog value makes an event when it has moved far enough, such as 1 % for the level. Values in 16 or 32 bits are rounded,
without decimals.

## What it covers

| Part | Covers |
| --- | --- |
| Reading | classes 0 to 3; groups 1, 10, 20, 21, 30 and 40 with their variations; events in groups 2, 11, 22, 32 and 42, with or without times; the name in group 110; a few device attributes in group 0 |
| Control | groups 12 and 41 by select and operate, direct operate, and direct operate without an answer |
| Others | setting the time in both ways, freezing counters, classes, enabling and disabling unsolicited messages, cold and warm restart, measuring the delay |

One master at a time: a new connection replaces the old one. An answer is one fragment of at most 2048 bytes; if more events wait,
the indications say so.

**Left out:** secure authentication, TLS, serial lines and UDP, double-bit inputs, setting deadbands, files, and clearing counters.

It has been checked with the master of [opendnp3](https://github.com/dnp3/opendnp3) and with Wireshark, which share no code with
it, but **not** with a real master station, and it has no conformance certificate.

## Break it

| Try this | To see whether your software |
| --- | --- |
| Untick **Answers the network**, open the door, close it, tick it again | gets both events with the times when they happened |
| The same with `-events 10` and **Move the clock on** by an hour | notices that events were lost, and reads everything again |
| **Switch on local** | says why a command was refused |
| Command the valve while the loop is in automatic | shows "automation inhibited" |
| **Its clock is ahead by** 3600 s | notices, and sets the time again |
| **Restart** | reads everything again, sets the time and allows unsolicited messages again |
| **Level transmitter's wire broken** | marks the level as bad, since the point is no longer online |
| **Mains power lost** | raises the alarm while the battery lasts |

A script can do the same:

```sh
curl -X POST http://localhost:8260/api/devices/1/actions -d '{"do": "door", "on": true}'
```

## Options

| Option | What it does |
| --- | --- |
| `-address` | DNP3 address of the RTU (default 10) |
| `-count` | How many RTUs, on ports one after another (default 1) |
| `-events` | How many events it keeps while nobody fetches them (default 1000) |
| `-listen` | TCP address to answer DNP3 on (default ":20000") |
| `-master` | DNP3 address of the master that it answers (default 1) |
| `-modbus` | TCP address to answer Modbus on; "" for none (default ":5021") |
| `-unsolicited` | Send events without being asked, once the master allows it |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the RTU (default "localhost:8260") |
