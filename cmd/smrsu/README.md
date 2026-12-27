# smrsu: a simulated roadside unit

The management of a roadside unit, the radio that talks to vehicles, for testing software that looks after them. It
speaks NTCIP 1218 over SNMP version 3. It has no radio.

![The page of smrsu. The unit sends to passing vehicles, and all its services are okay. Below are message counts, certificates, radios and stored messages.](images/page.png)

## Features

- **SNMP version 3:** signed and encrypted, as NTCIP 1218 asks for, with a choice of methods.
- **Services that depend on each other:** without satellites the clock is not exact enough, and the unit stops sending.
- **Certificates that run out:** move the clock on by days and watch them expire.
- **Counters** of what it sent and received, for each kind of message.
- **Standby, operation and reboot** by command.
- **Two versions:** NTCIP 1218 version 1 and 1A.

## Start

```sh
smrsu                                   # SNMP version 3 on UDP port 1271, the page on http://localhost:8206
smrsu -ntcip-version 1                  # version 1 instead of 1A
```

It answers only the user `rsu`, with the password `simulated-rsu` for signing (SHA256) and encrypting (AES256); options
change them.

Ctrl+C stops it. On Windows the program is `smrsu.exe`; in PowerShell, start it as `.\smrsu.exe`. The first time, Windows may
ask whether it may use the network. Say no if only software on the same computer uses it.

> [!IMPORTANT]
> The page answers only on this computer unless `-web` says otherwise, because anyone who can open it controls the unit.
> The SNMP port answers the whole network, with a password that everyone can read here. `-listen` limits it, such as `-listen 127.0.0.1:1271`.

## Read it

Its overall status (2 okay, 3 warning, 4 critical) and its mode (2 standby, 3 operate), with the [Net-SNMP](http://www.net-snmp.org)
tools:

```sh
snmpget -v3 -l authPriv -u rsu -a SHA-256 -A simulated-rsu -x AES-256 -X simulated-rsu localhost:1271 \
    1.3.6.1.4.1.1206.4.2.18.16.10.0 1.3.6.1.4.1.1206.4.2.18.16.2.0
```

Net-SNMP has to be built with AES-256 for this. If yours is not, start the unit with `-priv AES` and use `-x AES`.

## Break it

![The unit without satellites, too hot, nearly out of storage and with expired certificates. It has stopped sending, and the list of services says why.](images/broken.png)

| Try this | To see whether your software |
| --- | --- |
| Turn off **Satellites in view** | says that the unit stopped sending, and why |
| Turn off **Certificates to be had** and move the clock on by 5 days | warns before the certificates run out |
| Set **Temperature inside** to 88 °C | raises a warning |
| Set **Moved off its place** to 500 m | notices a unit that was moved or stolen |
| Press **Reboot** | waits for it, and does not report every service as failed |

## What it covers

- **Covered:** radios, satellites and position, stored messages (change and delete), message counters, certificates, services, modes, clock source, reboot.
- **Left out:** making new table rows, message forwarding, interface logs, service announcements, software installs, traps, DTLS.

It is not a certified reference and has not met real equipment. Where the text of the standard leaves something open or
contradicts itself, such as the number of `rsuPc5Status`, it follows the object definitions.

## Options

| Option | What it does |
| --- | --- |
| `-auth` | How messages are signed: SHA, SHA256 or SHA512 (default "SHA256") |
| `-auth-password` | Password to sign with (default "simulated-rsu") |
| `-count` | How many units, on ports one after another (default 1) |
| `-listen` | UDP address to answer SNMP on (default ":1271") |
| `-ntcip-version` | Version of NTCIP 1218: 1 or 1A (default "1A") |
| `-priv` | How messages are encrypted: AES or AES256 (default "AES256") |
| `-priv-password` | Password to encrypt with (default the one to sign with) |
| `-user` | SNMP version 3 user (default "rsu") |
| `-web` | Address of the web page; "" for none. Anyone who can open it can control the unit (default "localhost:8206") |
