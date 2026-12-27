# smsign: a simulated message sign

A dynamic message sign, for testing software that controls signs. It follows version 1 of NTCIP 1203, as older
signs do, or version 2, and shows its face on a web page where you can also break it.

![The page of smsign. The sign shows ROAD WORK, NEXT 5 KM. Below it are the state of the sign, switches to break it, its surroundings, and the SNMP requests that put the message up.](images/page.png)

## Features

- **Two versions of the standard:** every object of NTCIP 1203 version 1 or version 2, and nothing of the other version.
- **Three kinds of face:** full matrix of any size, three lines, or three lines of 18 character modules. Amber, ten numbered colors, shades of amber or 24-bit color.
- **Real message handling:** permanent, changeable, volatile and scheduled messages, with checksums, priorities, durations and the standard's error codes.
- **A face you can read:** the page draws each pixel, page by page, with flashing and moving text.
- **Faults on demand:** pixels, fan, light sensor, door, line power, controller, network.
- **A clock you can move:** see what happens when a message ends without waiting for it.
- **Many at once:** `-count 1000` starts a thousand signs in one program.

## Start

```sh
smsign                                  # SNMP on UDP port 1161, the page on http://localhost:8203
smsign -ntcip-version 2 -colors full    # a version 2 sign with 24-bit color, on the same ports
smsign -type char -no-beacons           # another kind of sign
smsign -count 1000 -web ""              # a thousand signs, on ports 1161 to 2160
```

| `-ntcip-version 2 -colors full` | `-type char` |
| --- | --- |
| ![A sign in color: CRASH AHEAD, USE EXIT 12](images/color.png) | ![A sign made of character modules: BRIDGE ICES BEFORE ROAD, SLOW DOWN](images/char.png) |

Ctrl+C stops it. On Windows the program is `smsign.exe`; in PowerShell, start it as `.\smsign.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the sign.
> The SNMP port answers the whole network, with a community name that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:1161`.

## Put up a message

The quickest way needs no other software. On the page, turn on **Switch on local** under *At the cabinet*, type a message
such as `[jp3]ROAD WORK[nl]AHEAD` and press **Show**. Turn the switch off again before you command the sign over the network.

Over SNMP it takes the steps of the standard: ask to change a stored message, write it, have it checked, and activate it
with its checksum. This shell script does it with the [Net-SNMP](http://www.net-snmp.org) tools:

```sh
sign=localhost:1161 table=1.3.6.1.4.1.1206.4.2.3.5.8.1 row=3.1     # changeable message 1
snmpset -v1 -c public $sign $table.9.$row i 6                      # modifyReq
snmpset -v1 -c public $sign $table.3.$row s "[jp3]ROAD WORK[nl]NEXT 5 KM" $table.8.$row i 3
snmpset -v1 -c public $sign $table.9.$row i 7                      # validateReq
sleep 1
crc=$(snmpget -v1 -c public -Oqv $sign $table.5.$row)
# 30 minutes, activation priority 200, memory type 3 (changeable), message 1, its checksum, our address
code=$(printf '%04X%02X%02X%04X%04X7F000001' 30 200 3 1 "$crc")
snmpset -v1 -c public $sign 1.3.6.1.4.1.1206.4.2.3.6.3.0 x "$code"
```

The picture at the top shows the result, with each of these requests in the log.

## Break it

![The same sign with 40 failed pixels, an open door and a failed fan. The page lists the faults pixel and fan in red.](images/broken.png)

The page can cut the power or the network, lose or delay requests, fail pixels, a fan or the light sensor, open the
door, switch the sign to local control and move its clock on, so that you need not wait for a message to end.

| Try this | To see whether your software |
| --- | --- |
| Break 10 pixels, or fail the fan | reads the error status and tells someone |
| Turn off **Answers the network** | notices that the sign is gone, and what it shows meanwhile |
| Set **Requests lost** to 30 % | repeats requests without sending a message twice |
| **Switch on local** | copes with a sign that refuses commands |
| **Restart** the controller | puts the right message back |
| **Move the clock on** by an hour | knows that its message has ended |

## What it covers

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
lamps or drums, so those tables are empty.

**Not covered:** serial links (PMPP) and STMP, traps, pixel service, a message shown while the power is out, tags
inside moving text, and in version 2 the auxiliary ports, which moved to NTCIP 1201.

This is not a certified reference. The rules for MULTI follow the published standards: section 3 of version 1
and section 6 of version 2 (02.35). Version 1 leaves several things open, such as a value that is wider than
its field; the sign then does what version 2 says. On a sign with full color `cf` also takes the ten numbered
colors of version 1, which the standard does not mention.

## Options

| Option | What it does |
| --- | --- |
| `-colors` | Amber, ten (the numbered colors) or, in version 2, shades (of amber) or full (default "amber") |
| `-community` | SNMP community for reading (default "public") |
| `-count` | How many signs, on ports one after another (default 1) |
| `-height` | Pixels down, for a full matrix (default 27) |
| `-listen` | UDP address to answer SNMP on (default ":1161") |
| `-messages` | Changeable messages it can store (default 50) |
| `-no-beacons` | A sign without beacons |
| `-ntcip-version` | Version of NTCIP 1203 that the sign follows: 1 or 2 (default 1) |
| `-type` | Full (full matrix), line (three lines) or char (three lines of 18 character modules) (default "full") |
| `-v2c` | Also answer SNMP version 2c, which signs of this age don't |
| `-validate-time` | How long the sign takes to check a message (default 300ms) |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the sign (default "localhost:8203") |
| `-width` | Pixels across, for a full matrix (default 125) |
| `-write-community` | SNMP community for writing (default the one for reading) |
