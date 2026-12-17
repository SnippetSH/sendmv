# sendmv

Sends one file from one of your devices to a folder you choose on another device, on the same network:

```
> smv -p 0 ./image.png ~/Desktop
connected to my-mac (192.168.1.20)
sent image.png -> ~/Desktop/image.png
```

Moving a file between different devices is often more awkward than it should be. A Windows PC and a Mac sit on the same desk, yet one file usually goes through a cloud drive, a messenger, a USB stick or a shared folder. sendmv skips the detour: no account, no server, no sync. Pair your devices once, leave the receiver listening, and send with one command. The command is `smv`.

It sends one file at a time. It does not send folders or keep anything in sync.

## Install

Requires Go.

```sh
go install ./cmd/smv
```

It lands in `%USERPROFILE%\go\bin` on Windows and `~/go/bin` on macOS / Linux. Check it works with

```sh
smv -h
```

## Usage

```sh
smv --register                   # on the receiver: wait for a device to pair
smv --register 192.168.1.10     # on the sender: pair with the receiver (once)
smv --listen                     # on the receiver: keep receiving
smv -p 0 ./image.png ~/Desktop   # on the sender: send a file
```

Pairing shows the same 6-digit code on both devices. Answer `y` on both if they match. After that the devices know each other by certificate fingerprint, and `--listen` accepts files only from paired devices.

| Command | What it does |
|---|---|
| `smv --register` | Wait for one device to pair on port `9001`, then exit. Works while `--listen` is running |
| `smv --register <ip>` | Pair with the device at `<ip>`, which is waiting with `smv --register` (or `ip:port`) |
| `smv --listen` | Receive files from paired devices until stopped. Files are saved under your home folder |
| `smv --listen <dir>` | Same, but save under `<dir>` instead of your home folder |
| `smv -p <peer> <file> <dst>` / `--peer` | Send `<file>` to the folder `<dst>` on `<peer>` (see below) |
| `smv -p list` | Show paired devices as `index: name (address)` |
| `smv --update <peer> <ip>` / `-u` | Change the address saved for `<peer>` (an index or a device name) to `<ip>` (or `ip:port`) |
| `smv --restart` | Start `smv --listen` at login (same as `--restart on`) |
| `smv --restart off` | Stop starting it at login |
| `smv --restart status` | Show whether it is registered |
| `smv -h` / `--help` | Show usage |

### Sending

`<peer>` is any of:

- an IP: `192.168.1.10`, or `192.168.1.10:9900` for another port
- an index: `0` is the first device you paired, `1` the second, ... (`smv -p list` shows them)
- a device name: the other device's host name

`<dst>` is a folder on the receiving side. The file keeps its name, and missing folders are created.

| `<dst>` | Saved to |
|---|---|
| `~/Desktop` or `Desktop` | `Desktop` under the receiver's listen folder (its home by default) |
| `D:\Projects` or `D:/Projects` | `D:\Projects` on a Windows receiver. Other receivers reject it |

The receiver writes to a temporary file, checks it with SHA-256, keeps the sender's permissions and modification time, and only then moves it into place. The sender exits with an error if the receiver could not save the file.

### Receiving in the background

`smv --restart` registers `smv --listen` to start at login. It takes effect from the next login.

| OS | What it does |
|---|---|
| macOS | Writes `~/Library/LaunchAgents/com.sendmv.listen.plist`. Whether it is registered is decided by that file alone |
| Windows | Copies `smv.exe` to `smvw.exe` in the app folder, marked so that it opens no console window, and registers it as `sendmv` under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` |

Pass a folder with `--listen` to register that too: `smv --restart --listen D:\inbox`.

On Windows, run `smv --restart` again after reinstalling `smv`, so that `smvw.exe` is rebuilt from the new version. If `smvw.exe` is running it cannot be replaced; stop it first (`Stop-Process -Name smvw`).

While listening, every connection, received file and error is written to `smv.log` in the app folder.

### Across networks

If you need to send between devices on different networks, use [Tailscale](https://tailscale.com/). Install it on both devices and sign in with the same account. Each device gets a `100.x.y.z` address that stays the same wherever it is, so pair and send with that address as you would on a LAN:

```sh
smv --register 100.64.0.10           # the receiver's Tailscale IP
smv -p 0 ./image.png ~/Desktop
```

No port forwarding is needed, it works behind CGNAT, and the receiver is never exposed to the internet.

If you already paired over the LAN, pairing again does not change the saved address. Change it on the sender with `smv --update 0 100.64.0.10`.

To accept connections only through Tailscale, set `listen_addr` in the receiver's `config.toml` to the receiver's own Tailscale IP (`tailscale ip -4`) and restart the listener:

```toml
[network]
  listen_addr = "100.64.0.10"
  port = 9900
```

If that address is not available yet, for example at login before Tailscale has connected, `--listen` keeps retrying until it is.

**Public IP with port forwarding (not recommended).** Forwarding the port on the receiver's router and sending to its public IP also works, but:

- **The public IP changes.** Home connections usually get a dynamic IP. A peer's address is saved when you pair, so once it changes, an index or name points at the old address until you run `smv --update`.
- **CGNAT:** if the WAN address on the router differs from your public IP, your ISP puts you behind another NAT, and port forwarding cannot reach you. Mobile networks are almost always like this.
- **Testing from inside:** many routers cannot connect to their own public IP from the LAN.
- **Exposure:** the port is open to the whole internet. `--listen` accepts only paired devices, but `smv --register` (waiting) accepts any device until the codes are compared.

## Files and settings

Everything lives in the app folder: `$SENDMV_HOME` if it is set, otherwise `sendmv` in the OS config folder (`%AppData%\sendmv` on Windows, `~/Library/Application Support/sendmv` on macOS, `~/.config/sendmv` on Linux).

| File | Contents |
|---|---|
| `config.toml` | Settings, including the port (`[network] port`, default `9900`) and the address to listen on (`[network] listen_addr`, default `0.0.0.0`, every interface) |
| `cert.pem`, `key.pem` | This device's identity. Deleting them makes it a new device to its peers |
| `peers.db` | Paired devices: fingerprint, name, address |
| `smv.log` | Log written by `--listen`. Moved to `smv.log.old` past 5 MB |

A sender connects to the port in its own `config.toml` unless `<peer>` includes one, so keep the port the same on your devices. Pairing always uses port `9001`, whatever `port` is set to.

## Notes

- **Who can write where:** a paired device can write anywhere under the receiver's listen folder, and to any drive on a Windows receiver. Pair only your own devices.
- **Firewall:** the receiver must allow inbound TCP on the port (default `9900`), and on `9001` while pairing.
- **macOS permissions:** when `smv` runs in the background, macOS asks for permission the first time it writes to Desktop, Documents or Downloads, and asks again after `smv` is reinstalled. Adding `smv` to Full Disk Access in System Settings avoids the prompts.

## License

[Apache License 2.0](LICENSE)
