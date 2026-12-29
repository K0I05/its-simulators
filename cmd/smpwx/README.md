# smpwx: a simulated visibility and present weather sensor

A Campbell Scientific CS125 beside a road, for testing software that reads one directly, without a weather station or data
logger in between. A real one has a serial line (RS-232 or RS-485); the simulator is what you see through a converter from
serial to TCP. It has a web page where you change the weather, break things and see each message.

![The page of smpwx in freezing fog: the trees beside the road vanish, and the lens of the detector is slightly dirty.](images/page.png)

## Features

- **Weather to choose from:** mist, fog, drizzle, rain, freezing rain, ice pellets, snow and hail, with matching codes, and any visibility you set.
- **By itself or when asked:** it sends every minute, as the real one does from the factory, and answers `POLL` at any time.
- **All twelve messages:** visibility only, SYNOP, METAR and generic SYNOP, each basic, partial and full.
- **Faults on demand:** dirty or blocked lenses, a weak light source, a cold hood, no outside temperature, a line at the wrong speed, wrong checksums, no answer.
- **Many at once:** `-count 200` starts two hundred of them on ports one after another.

## Start

```sh
smpwx                              # sends every minute on TCP port 4001, the page on http://localhost:8270
smpwx -weather "dense fog"         # starts in dense fog
smpwx -polled -id 2                # answers only when asked, with the ID 2
```

Ctrl+C stops it. On Windows the program is `smpwx.exe`; in PowerShell, start it as `.\smpwx.exe`.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the sensor.
> The line answers the whole network, without a password. `-listen` limits it, such as `-listen 127.0.0.1:4001`.

## Options

| Option | Default | |
| --- | --- | --- |
| `-listen` | `:4001` | TCP address of the line |
| `-web` | `localhost:8270` | address of the page; empty for none |
| `-count` | 1 | how many sensors, each on a port of its own |
| `-id` | 0 | ID of the sensor, 0 to 9 |
| `-message` | 5 | which message it sends, 0 to 11 |
| `-every` | `1m` | how often it sends by itself, `1s` to `10h` |
| `-polled` | off | send only when asked |
| `-check` | off | ignore commands with a wrong checksum |
| `-weather` | `clear` | the weather it starts with; `smpwx -h` lists them |

## On the line

It is text between STX and ETX, with spaces between the values and a checksum at the end:

```
5 0 0 60 151 M 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0.00 35 -4.0 -99 9B6A
```

That is message 5 of the sensor with the ID 0: no fault, every 60 seconds, 151 m, averaged over 1 minute, the alarms, no
particles, 0.00 mm/h, the SYNOP code 35 (freezing fog), −4.0 °C, no humidity sensor (−99). To ask for one, send
`POLL:0:0:3A3B:` and CR LF; the second number is the ID, and the last is the checksum of what is before it.

In the first minute after **Off and on**, the sensor has no particles and no rate yet, and sends −99.

## What it covers

The messages and checksums follow the maker's
[manual of the CS120A and CS125](https://s.campbellsci.com/documents/us/manuals/cs120a-cs125.pdf) and match its examples, except
its METAR example, whose checksum fits none of the ways we tried.

**Left out:** the `SET`, `GET` and other commands, user alarms (always off), the menu of the terminal, SDI-12, a humidity
sensor, and several sensors on one RS-485 line: here each has a port of its own. Which alarm leads to which status is our
reading of the manual. It has not been compared with a real CS125.
