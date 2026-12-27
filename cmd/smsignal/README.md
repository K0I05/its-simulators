# smsignal: a simulated traffic signal controller

A signal controller, for testing software that watches or controls signals, with an intersection of eight phases in
two rings and traffic that uses it.

![The page of smsignal. An intersection with queues of cars and green for the side road, the two rings with the place in the cycle, the state of the controller, and the SNMP requests.](images/page.png)

## Features

- **A working intersection:** eight phases in two rings with barriers, overlaps, walk signals, detectors, and cars that queue and leave.
- **Coordination:** patterns, splits, offsets and a schedule, or free running.
- **Trains, fire engines and buses:** preemption and signal priority (NTCIP 1211) at the press of a button.
- **Flash:** from the cabinet switch or because the monitor sees a conflict.
- **A field master:** `-master` adds an NTCIP 1210 master that runs the controllers in sections.
- **Many at once:** `-count 200` starts two hundred controllers in one program.

## Start

```sh
smsignal                         # SNMP on UDP port 1165, the page on http://localhost:8225
smsignal -ntcip-version 1        # only what version 1 of NTCIP 1202 has
smsignal -count 4 -master :1170  # four of them with a field master (NTCIP 1210), its page on http://localhost:8226
smsignal -count 200 -web ""      # two hundred of them, on ports 1165 to 1364
```

Ctrl+C stops it. On Windows the program is `smsignal.exe`; in PowerShell, start it as `.\smsignal.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the signals.
> The SNMP port answers the whole network, with a community name that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:1165`.

## Read and command it

With the [Net-SNMP](http://www.net-snmp.org) tools:

```sh
snmpget -v1 -c public localhost:1165 1.3.6.1.4.1.1206.4.2.1.1.4.1.4.1      # which phases are green
snmpset -v1 -c public localhost:1165 1.3.6.1.4.1.1206.4.2.1.4.14.0 i 2     # run pattern 2; 254 is free, 255 flash
```

The first answer has a bit for each phase, phase 1 the lowest: 136 is 8 + 128, phases 4 and 8. The controller gets in
step with a new pattern over the next cycles, which the page shows as "getting in step".

## The field master

With `-master` a field master runs the controllers over SNMP: two sections, one on the master's schedule and one
left to itself, control by hand, by a central system or by schedule, the backup time, a common cycle, and the
state of each controller. Its page sets patterns by hand.

![The page of the field master. Section 1 runs pattern 2, set by hand. Intersection 4 does not respond.](images/master.png)

## Break it

The page shows the intersection, its rings and every SNMP request, and can call preempts and buses, fail
detectors, put the cabinet in flash, cut the power or the network and set a pattern by hand.

| A fire engine from the west (preempt 3) | The monitor sees a conflict |
| --- | --- |
| ![Phases 2 and 5 are green, all others red, and the alarms say preempt](images/preempt.png) | ![Phases 2 and 6 flash yellow, the others red](images/flash.png) |

| Try this | To see whether your software |
| --- | --- |
| Tick **Train** or a **Fire engine** | shows the preempt, and that coordination comes back afterwards |
| **Monitor sees a conflict** | raises its most urgent alarm |
| Set a detector to **stuck** or **silent** | finds the bad detector |
| Ask for a **bus** on the side road | follows the priority request to its end |
| Turn off **Answers the network** on one of several | tells which intersection is gone, as the field master does |

## What it covers

| Covered | |
| --- | --- |
| Phases | minimum, extension, maximum, yellow, red, walk and pedestrian clearance, recalls, two rings with barriers, overlaps, detectors with faults, volume and occupancy |
| Coordination | patterns, splits, offsets with correction, sequences, free and flash, the schedule and clock (NTCIP 1201), backup time and who is in control |
| Preemption and priority | preempts with track clearance, dwell and exit; NTCIP 1211 requests, updates, cancels and their states |
| SNMP | version 1 with communities, and `-v2c`. Changes to phases, rings and the like take a database transaction, which checks them |

It follows version 1 (1202:1996) or version 2 (1202 v02), the default, and a test compares its objects with those MIBs.

**Not covered:** objects that are new in version 3, STMP, traps, PMPP, the block objects, the event log, the service
request object of 1211, and some options of phases and preempts. Of NTCIP 1210: its traffic-responsive algorithms,
configurable messages, passing on messages, block objects, and passing on special functions. It is not a certified
reference and was not compared with a real controller.

## Options

| Option | What it does |
| --- | --- |
| `-community` | SNMP community for reading (default "public") |
| `-count` | How many controllers, on ports one after another (default 1) |
| `-listen` | UDP address to answer SNMP on (default ":1165") |
| `-master` | UDP address of a field master (NTCIP 1210) for the controllers, like :1170; none unless given |
| `-master-web` | Address of the field master's web page; "" for none (default "localhost:8226") |
| `-no-priority` | A controller without signal priority (NTCIP 1211) |
| `-ntcip-version` | Version of NTCIP 1202 that the controller follows: 1 or 2 (default 2) |
| `-traffic` | How much traffic there is, in percent of an ordinary day (default 100) |
| `-v2c` | Also answer SNMP version 2c |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the signals (default "localhost:8225") |
| `-write-community` | SNMP community for writing (default the one for reading) |
