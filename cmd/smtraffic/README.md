# smtraffic: a simulated detector, counting station or ramp meter

A vehicle detector, a data collection station or a ramp meter, for testing software that reads or commands them. It
follows the published standards strictly, and has a web page where you change the traffic, break things and see each
SNMP request.

![The page of smtraffic as a detector. Four lanes with their last counts, occupancy and speed, and a lit output for a wrong-way driver.](images/detector.png)

## Features

- **Three devices in one program:** a detector, a counting station and a ramp meter.
- **Traffic you set:** none, light, normal, heavy, a queue or standing, for all lanes or each one, or your own flow and speed.
- **Incidents:** a stopped vehicle and a wrong-way driver, each with its own output.
- **A day of counts:** the station starts with the data files of the past day, for download over FTP.
- **A meter that reacts:** the ramp meter slows the ramp down when the main road fills up, and lets go of commands that nobody repeats.
- **Many at once:** `-count 500` starts five hundred devices in one program.

## Start

```sh
smtraffic                               # NTCIP 1209 version 1: SNMP on UDP port 1171, the page on http://localhost:8211
smtraffic -ntcip-version 2              # a version 2 detector, which tells classes of vehicle apart
smtraffic -device station               # NTCIP 1206: 1172, 8212, and a day of data files over FTP on 2121
smtraffic -device ramp                  # NTCIP 1207 version 1: 1173, 8213; -ntcip-version 2 works here too
smtraffic -count 500 -web ""            # many of them, on ports one after another
```

Ctrl+C stops it. On Windows the program is `smtraffic.exe`; in PowerShell, start it as `.\smtraffic.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the device.
> The SNMP port answers the whole network, with a community name that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:1171`.

## The three devices

| Device | Follows | What it does |
| --- | --- | --- |
| Detector | 1209 v01.18 or v02.18 (MIB v02.17) | a zone for each lane, sample periods, faults, outputs with fail safe and override, and two outputs for a stopped vehicle and a wrong-way driver |
| Station | 1206 v01.23 | two binned studies, by class and by speed, in hourly files in BER or OER (`-oer`) |
| Ramp meter | 1207 v01.17 or v02.14 | the signal's intervals, command sources and their priority, lapsing commands, fixed and traffic responsive rates, queues |

### Detector

Read the last finished sample of zone 1 with the [Net-SNMP](http://www.net-snmp.org) tools: vehicles, occupancy in tenths
of a percent, and speed in tenths of a km/h.

```sh
snmpget -v1 -c public localhost:1171 1.3.6.1.4.1.1206.4.2.4.3.1.1.2.1 \
    1.3.6.1.4.1.1206.4.2.4.3.1.1.3.1 1.3.6.1.4.1.1206.4.2.4.3.1.1.4.1
```

A sample takes 20 seconds, so wait for the first one; `-period 5s` makes them shorter.

### Counting station

![The page of a counting station with its lanes, the list of its hourly data files, and the traffic](images/station.png)

The page lists the data files. The FTP server hands out a file by its full name, and has no directory listing:

```sh
curl --ftp-method nocwd -O ftp://localhost:2121/data/s1261226T23.dcm      # take a name from the page
```

### Ramp meter

![The page of a ramp meter. The main road is 35 % occupied, so both lanes of the ramp are held to 240 vehicles an hour, with cars waiting.](images/ramp.png)

Here the main road was set to **queue**, and the meter answers with its lowest rate. With normal traffic it leaves the
signal green.

## Break it

| Try this | To see whether your software |
| --- | --- |
| Tick **WRONG WAY** on a detector | raises the alarm at once, not with the next sample |
| Set a zone to **max presence** or **no activity** | leaves its counts out |
| Turn off **Gives out files** on a station | fetches the missed files later |
| **Move the clock on** by an hour on a station | finds the new files |
| Turn off a **Main road detector** on a ramp meter | shows that the rate rests on fewer detectors |
| Set a lane by hand under **At the cabinet** | sees that its own command is not in force |

## What it covers

It has only been checked against the standards' texts, MIBs and examples and against SignalsMesh, not against real
equipment, and version 2 of 1207 against its text alone, since we found no MIB for it.

**Left out:** STMP, traps, setting up a station's studies over SNMP, studies of single vehicles, a detector's own set-up
beyond the zones it has, and on ramp meters the schedule, groups of lanes that depend on each other and version 2's block
objects.

## Options

| Option | What it does |
| --- | --- |
| `-community` | SNMP community for reading (default "public") |
| `-count` | How many devices, on ports one after another (default 1) |
| `-device` | Detector (NTCIP 1209), station (1206) or ramp (1207) (default "detector") |
| `-ftp` | TCP address for the data files of a station (default ":2121") |
| `-ftp-password` | Password for a station's files (default any) |
| `-ftp-user` | User for a station's files (default "anonymous") |
| `-lanes` | Lanes of traffic, 1 to 8 (default 4), or metered lanes on a ramp, 1 to 4 (default 2) |
| `-listen` | UDP address to answer SNMP on (default :1171 for a detector, :1172 station, :1173 ramp) |
| `-ntcip-version` | Version of NTCIP 1209 or 1207 that the device follows: 1 or 2 (default 1) |
| `-oer` | A station that writes its data files in OER instead of BER |
| `-period` | How long a detector's samples (default 20s) or a station's recording intervals (15m) are |
| `-v2c` | Also answer SNMP version 2c, which equipment of this age often doesn't |
| `-web` | Address of the web page (default localhost:8211, 8212 or 8213); "" for none. Anyone who can open it can control the device (default "auto") |
| `-write-community` | SNMP community for writing (default the one for reading) |
