# smess: a simulated road weather station

A road weather station, for testing software that reads them, with a web page to watch and break it. It follows version 1 of NTCIP 1204 unless told otherwise.

```sh
smess                                    # version 1: SNMP on UDP port 11204, the page on http://localhost:8224
smess -ntcip-version 4 -weather snow     # or 2 or 3; the weather changes every 10 minutes unless you choose one
smess -first-edition                     # version 1 from before its amendment of September 1998
smess -mobile                            # a station on a truck that spreads salt
smess -count 200 -web ""                 # two hundred stations, on ports 11204 to 11403
```

The weather acts on the road: it gets wet, freezes, thaws, and salt lowers its freezing point. The page sets the
weather or any one measure, fails sensors with the standard's error codes, opens the door, cuts the line power, the
network or the power, loses or delays requests, runs the sprayer, empties its tank, moves the clock on, and shows
every SNMP request with object names. The page answers only on this computer unless `-web` says otherwise.

A test compares its objects with the MIB of each version (1: amended edition, 2: 02.23, 3: 03.07, 4: 04.22 as
corrected by the published 04.26). A version 1 station has nothing of later ones. Objects that a version calls
deprecated are there only with `-older`, except visibility, which version 4 deprecates without a successor. Version 2
was at hand only as drafts, which number two subsurface objects differently from the other versions. Not covered: the
compressed block objects, traps, STMP, serial links, and the picture files of the snapshot cameras. It is not a
certified reference, and has not been compared with a real station.

`smess -h` lists every option. Ctrl+C stops it.

On Windows the program is `smess.exe`; in PowerShell, start it as `.\smess.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
