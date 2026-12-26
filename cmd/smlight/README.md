# smlight: a simulated street lighting controller

A lighting controller with its lights, circuits and zones, for testing software that runs lights. It speaks NTCIP 1213
over SNMP.

```sh
smlight                                 # 24 lights, SNMP on UDP port 1261, the page on http://localhost:8205
smlight -ntcip-version 2 -lamp hps      # version 2, with sodium lamps that must warm up; also 3 and draft
```

The web page shows every SNMP request, and the equipment can be broken there. Anyone who can open the page or reach the
SNMP port controls it, so the page answers only on this computer unless `-web` says otherwise.

- **Covered:** luminaires, circuits, services, zones, schedule and clock (NTCIP 1201), light sensor, astronomical clock, overrides and their ends; failed lamps, drivers and starters, tilted poles, lost links, tripped breakers, leakage.
- **Left out:** power quality sensors, vehicle chargers, demand response, power outage messages, adaptive control, logs, traps.

It is not a certified reference and has not met real equipment. Where the text of the standard leaves something open or
contradicts itself, it follows the object definitions.

`smlight -h` lists every option. Ctrl+C stops it.

On Windows the program is `smlight.exe`; in PowerShell, start it as `.\smlight.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
