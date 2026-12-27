# smcam: a simulated network camera

A road with traffic, seen by a fixed or a pan-tilt-zoom camera that speaks ONVIF, streams H.264 over RTSP and serves
JPEG snapshots, for testing software that uses cameras.

![The page of smcam. The picture shows a highway with traffic and a sign for exit 12. Beside it are the camera's state and the switches to break it, below it the requests, with refused and accepted sign-ins.](images/page.png)

## Features

- **ONVIF:** device, media and, on a moving camera, pan-tilt-zoom services. `-onvif-profile T` adds the newer media service.
- **Live video:** two H.264 streams over RTSP, 1280 × 720 and 640 × 360.
- **Snapshots** as JPEG.
- **A scene that moves:** traffic on a road that looks right from every direction and zoom, with the camera's name, clock and position in the picture.
- **Presets:** three to begin with.
- **Found by itself:** it answers searches for cameras on the network (WS-Discovery).
- **Many at once:** `-count 20` starts twenty cameras in one program.

The three presets, Northbound, Southbound and Depot:

![Three views from the same camera: the road north, the road south, and a depot building](images/presets.png)

## Start

```sh
smcam                                   # ONVIF on port 8081, RTSP on 8554, the page on http://localhost:8215
smcam -type fixed -onvif-profile T      # a fixed camera that also offers the media service of Profile T
smcam -count 20                         # twenty cameras, on ports 8081 to 8100 and 8554 to 8573
```

Sign in to it as `admin` with the password `smcam`.

Ctrl+C stops it. On Windows the program is `smcam.exe`; in PowerShell, start it as `.\smcam.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the camera.
> The ONVIF and RTSP ports answer the whole network, to anyone who knows the password.

## Look through it

ONVIF software finds everything at `http://localhost:8081/onvif/device_service`. Without any, take a snapshot, or watch
the video with ffplay or VLC:

```sh
curl --digest -u admin:smcam -o snapshot.jpg http://localhost:8081/snapshot/Profile_1.jpg
ffplay -rtsp_transport tcp rtsp://admin:smcam@localhost:8554/Profile_1       # Profile_2 is the smaller stream
```

## Break it

The page shows the picture and every request, and can take the camera off the network, black out its picture, refuse
snapshots, block the motor, set its clock wrong and have it give out an address that leads nowhere, as cameras behind a
router do.

| Try this | To see whether your software |
| --- | --- |
| Turn off **Has a picture** | tells a black picture from a good one |
| Turn off **Takes snapshots** | falls back to the video, or says what is wrong |
| Turn off **Motor works** | notices that the camera did not turn |
| Turn off **Gives its real address** | uses the address you gave it |
| Set **Clock is off by** to 3600 | can still sign in, since ONVIF sign-in depends on the time |

**Not covered:** H.265, sound, events, analytics and recordings, more than one user, and HTTPS. It has not been compared
with a real camera.

## Options

| Option | What it does |
| --- | --- |
| `-count` | How many cameras, on ports one after another (default 1) |
| `-discovery` | Answer searches for cameras on the network (default true) |
| `-fps` | Frames a second, 1 to 30 (default 10) |
| `-listen` | Address of the ONVIF services and snapshots (default ":8081") |
| `-name` | Name shown on the picture (default "CAMERA") |
| `-onvif-profile` | S, or T to also offer the newer media service (default "S") |
| `-password` | Password; "" lets everyone in (default "smcam") |
| `-rtsp-port` | Port of the video (default 8554) |
| `-type` | Ptz (pan, tilt and zoom) or fixed (default "ptz") |
| `-username` | User to sign in as (default "admin") |
| `-web` | Address of the web page; "" for none. Anyone who can open it can break the camera (default "localhost:8215") |
