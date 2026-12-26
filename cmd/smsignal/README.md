# smsignal: a simulated traffic signal controller

A signal controller, for testing software that watches or controls signals, with an intersection of eight phases in
two rings and traffic that uses it:

```sh
smsignal                         # SNMP on UDP port 1165, the page on http://localhost:8225
smsignal -ntcip-version 1        # only what version 1 of NTCIP 1202 has
smsignal -count 4 -master :1170  # four of them with a field master (NTCIP 1210), its page on http://localhost:8226
smsignal -count 200 -web ""      # two hundred of them, on ports 1165 to 1364
```

The page shows the intersection, its rings and every SNMP request, and can call preempts and buses, fail
detectors, put the cabinet in flash, cut the power or the network and set a pattern by hand. Anyone who can open
the page or reach the SNMP port controls it, so the page answers only on this computer unless `-web` says
otherwise.

| Covered | |
| --- | --- |
| Phases | minimum, extension, maximum, yellow, red, walk and pedestrian clearance, recalls, two rings with barriers, overlaps, detectors with faults, volume and occupancy |
| Coordination | patterns, splits, offsets with correction, sequences, free and flash, the schedule and clock (NTCIP 1201), backup time and who is in control |
| Preemption and priority | preempts with track clearance, dwell and exit; NTCIP 1211 requests, updates, cancels and their states |
| SNMP | version 1 with communities, and `-v2c`. Changes to phases, rings and the like take a database transaction, which checks them |

With `-master` a field master runs the controllers over SNMP: two sections, one on the master's schedule and one
left to itself, control by hand, by a central system or by schedule, the backup time, a common cycle, and the
state of each controller. Its page sets patterns by hand. Not covered of NTCIP 1210: its traffic-responsive
algorithms, configurable messages, passing on messages, block objects, and passing on special functions.

It follows version 1 (1202:1996) or version 2 (1202 v02), the default, and a test compares its objects with those
MIBs. Not covered: objects that are new in version 3, STMP, traps, PMPP, the block objects, the event log,
the service request object of 1211, and some options of phases and preempts. It is not a certified reference and
was not compared with a real controller.

`smsignal -h` lists every option. Ctrl+C stops it.

On Windows the program is `smsignal.exe`; in PowerShell, start it as `.\smsignal.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
