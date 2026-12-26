# smsign: a simulated message sign

A dynamic message sign, for testing software that controls signs. It follows version 1 of NTCIP 1203, as older
signs do, or version 2, and shows its face on a web page where you can also break it:

```sh
smsign                                  # SNMP on UDP port 1161, the page on http://localhost:8203
smsign -ntcip-version 2 -colors full    # a version 2 sign with 24-bit color, on the same ports
smsign -type char -no-beacons           # another kind of sign; smsign -h lists the options
smsign -count 1000 -web ""              # a thousand signs, on ports 1161 to 2160
```

The page shows every SNMP request with object names, and can cut the power or the network, lose or delay
requests, fail pixels, a fan or the light sensor, open the door, switch the sign to local control and move
its clock on, so that you need not wait for a message to end. Anyone who can open the page or reach the SNMP
port controls the sign, so the page answers only on this computer unless `-web` says otherwise.

| Covered | |
| --- | --- |
| Messages | permanent, changeable, volatile, current and scheduled ones, with the states, checks, checksums, priorities and activation errors of the version |
| MULTI markup | `cb` `cf` `f1`-`f11` `fl` `fo` `hc` `jl` `jp` `mv` `nl` `np` `pt` `sc`, with error codes and positions. In version 2 also `cr` `f12` `f13` `g` `pb` `tr` and red, green and blue |
| Falling back | the messages after a power loss, a reset, lost communications and the end of a message; the schedule and the clock (NTCIP 1201) |
| Equipment | fonts that can be read and written, brightness, beacons, pixel, fan and lamp tests, short error status, temperatures, power. In version 1 auxiliary ports; in version 2 graphics that can be read and written, and tables of pixels, power supplies, fans and sensors |
| SNMP | version 1 with communities; a request that fails changes nothing. `-v2c` adds version 2c |

In either version it has every object of that version's MIB (1: the edition of August 2000, 2: 02.35), and a
test compares the two. A version 1 sign has nothing of version 2: no blank message type, graphics or 24-bit
color. A version 2 sign also has its state machines for fonts, graphics, messages and local control; it has no
lamps or drums, so those tables are empty. Not covered: serial links (PMPP) and STMP, traps, pixel service, a
message shown while the power is out, and in version 2 the auxiliary ports, which moved to NTCIP 1201.

This is not a certified reference. The rules for MULTI follow the published standards: section 3 of version 1
and section 6 of version 2 (02.35). Version 1 leaves several things open, such as a value that is wider than
its field; the sign then does what version 2 says. On a sign with full color `cf` also takes the ten numbered
colors of version 1, which the standard does not mention. Tags inside moving text are not supported.

`smsign -h` lists every option. Ctrl+C stops it.

On Windows the program is `smsign.exe`; in PowerShell, start it as `.\smsign.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
