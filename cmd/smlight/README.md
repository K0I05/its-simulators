# smlight: a simulated street lighting controller

A lighting controller with its lights, circuits and zones, for testing software that runs lights. It speaks NTCIP 1213
over SNMP.

![The page of smlight at night. Main Street is dimmed to 50 %. One lamp has failed, one pole is tilted, one light has lost its link, and a tripped breaker leaves every third light without power.](images/page.png)

## Features

- **A street you can see:** each light with its level, on a sky that follows the sun.
- **Lights, circuits and zones:** switch and dim one light or a whole zone.
- **Several ways to switch:** by schedule, by light sensor, by the sunrise and sunset it works out, or by command.
- **LED or sodium lamps:** `-lamp hps` gives sodium lamps that must warm up.
- **Faults on demand:** lamps, drivers, starters, tilted poles, lost links, tripped breakers and leakage.
- **Energy and power** for each circuit.

## Start

```sh
smlight                                 # 24 lights, SNMP on UDP port 1261, the page on http://localhost:8205
smlight -ntcip-version 2 -lamp hps      # version 2, with sodium lamps that must warm up; also 3 and draft
```

Ctrl+C stops it. On Windows the program is `smlight.exe`; in PowerShell, start it as `.\smlight.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the lights.
> The SNMP port answers the whole network, with a community name that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:1261`.

## Command it

Keep zone 1, Main Street, on at half its light, with the [Net-SNMP](http://www.net-snmp.org) tools, and read back the level
of light 1:

```sh
snmpset -v1 -c public localhost:1261 1.3.6.1.4.1.1206.4.2.13.5.1.1.5.1 i 1 1.3.6.1.4.1.1206.4.2.13.5.1.1.11.1 i 50
snmpget -v1 -c public localhost:1261 1.3.6.1.4.1.1206.4.2.13.2.1.1.18.1
```

The lights move to the new level within half a minute, which the page shows.

## Break it

Select a light on the page and choose its fault. Circuits have a **Trip** button and a leakage current, and the sky can be
set to night or day.

| Try this | To see whether your software |
| --- | --- |
| Set a light to **lamp failed** or **goes on and off** | makes work for the repair crew |
| Set a light to **pole tilted** | treats it as more urgent than a failed lamp |
| **Trip** a circuit | sees one cause and not eight failed lights |
| Raise the **leakage** of a circuit | warns about it |
| Press **Day** while the lights are on by command | finds lights that burn in daylight |

## What it covers

- **Covered:** luminaires, circuits, services, zones, schedule and clock (NTCIP 1201), light sensor, astronomical clock, overrides and their ends; failed lamps, drivers and starters, tilted poles, lost links, tripped breakers, leakage.
- **Left out:** power quality sensors, vehicle chargers, demand response, power outage messages, adaptive control, logs, traps.

It is not a certified reference and has not met real equipment. Where the text of the standard leaves something open or
contradicts itself, it follows the object definitions.

## Options

| Option | What it does |
| --- | --- |
| `-circuits` | How many circuits feed them (default 3) |
| `-community` | SNMP community for reading (default "public") |
| `-count` | How many controllers, on ports one after another (default 1) |
| `-lamp` | Led, or hps (high pressure sodium, which has to warm up) (default "led") |
| `-lights` | How many lights (default 24) |
| `-listen` | UDP address to answer SNMP on (default ":1261") |
| `-ntcip-version` | Version of NTCIP 1213: 2, 3, or draft for the numbering of the MIB file 1213v0219 (default "3") |
| `-v2c` | Also answer SNMP version 2c |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the lights (default "localhost:8205") |
| `-write-community` | SNMP community for writing (default the one for reading) |
