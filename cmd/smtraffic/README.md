# smtraffic: a simulated detector, counting station or ramp meter

A vehicle detector, a data collection station or a ramp meter, for testing software that reads or commands them. It
follows the published standards strictly, and has a web page where you change the traffic, break things and see each
SNMP request:

```sh
smtraffic                               # NTCIP 1209 version 1: SNMP on UDP port 1171, the page on http://localhost:8211
smtraffic -ntcip-version 2              # a version 2 detector, which tells classes of vehicle apart
smtraffic -device station               # NTCIP 1206: 1172, 8212, and a day of data files over FTP on 2121
smtraffic -device ramp                  # NTCIP 1207 version 1: 1173, 8213; -ntcip-version 2 works here too
smtraffic -count 500 -web ""            # many of them, on ports one after another; smtraffic -h lists the options
```

| Device | Follows | What it does |
| --- | --- | --- |
| Detector | 1209 v01.18 or v02.18 (MIB v02.17) | a zone for each lane, sample periods, faults, outputs with fail safe and override, and two outputs for a stopped vehicle and a wrong-way driver |
| Station | 1206 v01.23 | two binned studies, by class and by speed, in hourly files in BER or OER (`-oer`) |
| Ramp meter | 1207 v01.17 or v02.14 | the signal's intervals, command sources and their priority, lapsing commands, fixed and traffic responsive rates, queues |

It has only been checked against the standards' texts, MIBs and examples and against SignalsMesh, not against real
equipment, and version 2 of 1207 against its text alone, since we found no MIB for it. Left out: STMP, traps,
setting up a station's studies over SNMP, studies of single vehicles, a detector's own set-up beyond the zones it
has, and on ramp meters the schedule, groups of lanes that depend on each other and version 2's block objects.

`smtraffic -h` lists every option. Ctrl+C stops it.

On Windows the program is `smtraffic.exe`; in PowerShell, start it as `.\smtraffic.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
