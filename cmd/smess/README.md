# smess: a simulated road weather station

A road weather station, for testing software that reads them, with a web page to watch and break it. It follows version 1 of NTCIP 1204 unless told otherwise.

![The page of smess in snow. The station stands beside a road with two sensors, both covered with 7.5 mm of snow. Below are the road's condition, the weather, the sensors, the station and the SNMP requests.](images/page.png)

## Features

- **Four versions of the standard:** NTCIP 1204 version 1, before or after its amendment, and versions 2, 3 and 4.
- **Weather that acts on the road:** it gets wet, freezes and thaws, snow piles up, and salt lowers the freezing point.
- **Nine kinds of weather:** clear, rain, downpour, freezing rain, snow, frost, fog, gale, heat, or a change every 10 minutes. Or set any one measure yourself.
- **Sensors that fail as the standard says:** no response, cut cable, short circuit, dirty lens, with the values for "no reading".
- **A sprayer and still cameras** in versions 2 to 4, and a station on a truck that spreads salt with `-mobile`.
- **Many at once:** `-count 200` starts two hundred stations in one program.

## Start

```sh
smess                                    # version 1: SNMP on UDP port 11204, the page on http://localhost:8224
smess -ntcip-version 4 -weather snow     # or 2 or 3; the weather changes every 10 minutes unless you choose one
smess -first-edition                     # version 1 from before its amendment of September 1998
smess -mobile                            # a station on a truck that spreads salt
smess -count 200 -web ""                 # two hundred stations, on ports 11204 to 11403
```

Ctrl+C stops it. On Windows the program is `smess.exe`; in PowerShell, start it as `.\smess.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the station.
> The SNMP port answers the whole network, with a community name that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:11204`.

## Read it

With the [Net-SNMP](http://www.net-snmp.org) tools, the air temperature, the state of the road and its surface temperature:

```sh
snmpget -v1 -c public localhost:11204 1.3.6.1.4.1.1206.4.2.5.2.5.2.1.3.1 \
    1.3.6.1.4.1.1206.4.2.5.2.9.2.1.7.1 1.3.6.1.4.1.1206.4.2.5.2.9.2.1.8.1
```

Temperatures are in tenths of a degree, so -40 is -4.0 °C. The log on the page shows each request with the names of its
objects and values, such as `essSurfaceStatus.1 = snowWarning (9)`.

Choose **freezing rain** and press **1 hour** beside *Move the clock on* to have ice on the road at once.

## Break it

![The same station with its door open, on battery, with the wind sensor failed and the cable of road sensor 2 cut. The log shows essSurfaceTemperature.2 = 1001 and essPavementSensorError.2 = cutCable.](images/broken.png)

The page sets the weather or any one measure, fails sensors with the standard's error codes, opens the door, cuts the
line power, the network or the power, loses or delays requests, runs the sprayer, empties its tank, moves the clock on,
and shows every SNMP request with object names.

| Try this | To see whether your software |
| --- | --- |
| Set a road sensor to **cut cable** | takes 1001 for "no reading" and not for 100.1 °C |
| Turn off **Wind works** | shows a missing wind and not 6553.5 m/s |
| Turn off **Line power present** | warns before the battery is empty |
| Turn on **Cabinet door open** | tells someone |
| Choose **gale** or **fog** | raises its warnings, and ends them afterwards |

From version 2 on there is also a sprayer that keeps the bridge from freezing. Here it has just run: the bridge deck has
salt and less ice than the lane beside it.

![A version 4 station in freezing rain, spraying the bridge deck. Lane 1 has 1.22 mm of ice, the bridge 0.57 mm and 20 g/m² of salt.](images/sprayer.png)

## What it covers

A test compares its objects with the MIB of each version (1: amended edition, 2: 02.23, 3: 03.07, 4: 04.22 as
corrected by the published 04.26). A version 1 station has nothing of later ones. Objects that a version calls
deprecated are there only with `-older`, except visibility, which version 4 deprecates without a successor. Version 2
was at hand only as drafts, which number two subsurface objects differently from the other versions.

**Not covered:** the compressed block objects, traps, STMP, serial links, and the picture files of the snapshot cameras.
It is not a certified reference, and has not been compared with a real station.

## Options

| Option | What it does |
| --- | --- |
| `-basic` | A simple station, with only what the standard asks of one |
| `-community` | SNMP community for reading (default "public") |
| `-count` | How many stations, on ports one after another (default 1) |
| `-first-edition` | A version 1 station from before its amendment of September 1998, with other numbers for location and description |
| `-latitude` | Where it is (default a mountain pass in Colorado) |
| `-listen` | UDP address to answer SNMP on (default ":11204") |
| `-longitude` | Where it is |
| `-mobile` | A station on a truck that drives around and spreads salt |
| `-no-sprayer` | Without the sprayer that versions 2 to 4 describe |
| `-ntcip-version` | Version of NTCIP 1204 that the station follows: 1 to 4 (default 1) |
| `-older` | Keep the objects that the version calls deprecated |
| `-road` | Sensors in the road; every second one is on a bridge (default 2; -1 for none) |
| `-subsurface` | Probes below the road (default 1; -1 for none) |
| `-temperature` | Air temperature sensors (default 1; -1 for none) |
| `-v2c` | Also answer SNMP version 2c, which older stations don't |
| `-weather` | Changing (every 10 minutes), clear, rain, downpour, freezing rain, snow, frost, fog, gale or heat (default "changing") |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the station (default "localhost:8224") |
| `-wind` | Wind sensors (default 1; more from version 2 on; -1 for none) |
| `-write-community` | SNMP community for writing (default the one for reading) |
