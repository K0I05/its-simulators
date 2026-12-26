# smcam: a simulated network camera

A road with traffic, seen by a fixed or a pan-tilt-zoom camera that speaks ONVIF, streams H.264 over RTSP and serves
JPEG snapshots, for testing software that uses cameras.

```sh
smcam                                   # ONVIF on port 8081, RTSP on 8554, the page on http://localhost:8215
smcam -type fixed -onvif-profile T      # a fixed camera that also offers the media service of Profile T
smcam -count 20                         # twenty cameras, on ports 8081 to 8100 and 8554 to 8573
```

Sign in to it as `admin` with the password `smcam`. The page shows the picture and every request, and can take the
camera off the network, black out its picture, refuse snapshots, block the motor, set its clock wrong and have it give out an
address that leads nowhere, as cameras behind a router do. Not covered: H.265, sound, events, analytics and recordings,
more than one user, and HTTPS.

`smcam -h` lists every option. Ctrl+C stops it.

On Windows the program is `smcam.exe`; in PowerShell, start it as `.\smcam.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
