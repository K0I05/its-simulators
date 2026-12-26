# smrsu: a simulated roadside unit

The management of a roadside unit, the radio that talks to vehicles, for testing software that looks after them. It
speaks NTCIP 1218 over SNMP version 3. It has no radio.

```sh
smrsu                                   # SNMP version 3 on UDP port 1271, the page on http://localhost:8206
smrsu -ntcip-version 1                  # version 1 instead of 1A
```

It answers only the user `rsu`, with the password `simulated-rsu` for signing (SHA256) and encrypting (AES256); options
change them.

The web page shows every SNMP request, and the equipment can be broken there. Anyone who can open the page or reach the
SNMP port controls it, so the page answers only on this computer unless `-web` says otherwise.

- **Covered:** radios, satellites and position, stored messages (change and delete), message counters, certificates, services, modes, clock source, reboot.
- **Left out:** making new table rows, message forwarding, interface logs, service announcements, software installs, traps, DTLS.

It is not a certified reference and has not met real equipment. Where the text of the standard leaves something open or
contradicts itself, such as the number of `rsuPc5Status`, it follows the object definitions.

`smrsu -h` lists every option. Ctrl+C stops it.

On Windows the program is `smrsu.exe`; in PowerShell, start it as `.\smrsu.exe`. The first time, Windows may ask
whether it may use the network. Say no if only software on the same computer uses it.
