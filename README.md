# blstat

🔋 **Bluetti power station status over Bluetooth LE** — a small, colorful, pure-Go CLI that shows battery level, charge/discharge power and time left for one or many Bluetti stations. Linux and Windows, no cloud, no app.

```
NAME     MODEL    BATTERY          STATE                IN       OUT     NET          ETA  MODE      RSSI
ups      AC200PL  ██████░░░░  62%  ▲ charging     AC 927 W  AC 154 W  +773 W     ~29m→80%  bypass    -64 dBm
router   EB3A     ████░░░░░░  41%  ▼ discharging       0 W   DC 38 W   -38 W    ~2h53m→0%  turbo     -78 dBm
balcony  EB3A     ██░░░░░░░░  17%  ▲ charging     DC 146 W   DC 12 W  +134 W  ~1h40m→100%  standard  -71 dBm
garage   EB3A     ✗ not found in scan (asleep, out of range or already connected to the BLUETTI app?)
```
<sub>Output of `blstat -demo`.</sub>

## ✨ Features

- 📡 Talks to the station directly over BLE (Bluetti IoT protocol v1, Modbus over GATT)
- 🎨 Colored table: SOC bar, charging / discharging / full, input and output power, net power, ETA to the charge limit or to empty
- 🔎 `-scan` finds every Bluetti nearby and writes them to the config file
- 👀 `-watch N` keeps connections open and refreshes like `top`
- 🧾 `-json` for scripts, `-check` with Nagios-style exit codes for cron and alerts
- 🔒 Read-only: blstat never writes a register, so it cannot switch outputs or power anything off

## 🔌 Supported devices

| Model   | Status | Notes |
|---------|--------|-------|
| AC200PL | ✅ tested | grid V/Hz, output mode, UPS mode, SOC charge range, AC/DC switches |
| AC200L  | ✅ same register map as AC200PL | |
| EB3A    | ✅ tested | charging mode, eco, AC/DC switches |
| other IoT v1 devices | ⚠️ basic | SOC, input/output power only |

Stations that need the newer encrypted protocol (IoT v2) are not supported yet.

## 📦 Install

Download a zip for your platform from the releases page (Linux amd64/arm64/armv6/armv7, Windows amd64/arm64), or build it:

```sh
git clone https://github.com/rguziy/blstat && cd blstat
make              # list of targets
make build        # host build into dist/blstat
make all          # every platform: zip archives + SHA256SUMS in dist/
```

Requires Go 1.23+ and `zip` for `make all`. Linux uses BlueZ over D-Bus (no cgo); Windows uses WinRT. macOS needs cgo (CoreBluetooth): `CGO_ENABLED=1 go build ./cmd/blstat` on a Mac.

## 🚀 Usage

```sh
blstat -scan                  # first run: find stations and write them to the config file
blstat                        # read all stations from the config
blstat ups=D4:8C:49:1B:52:1E  # or pass stations directly (NAME=MAC[@MODEL])
blstat -v                     # details: grid, PV, switches, firmware
blstat -watch 10              # live view, Ctrl+C to quit
blstat -json
blstat -check -grid           # exit 0/1/2/3
```

`blstat -scan` creates `~/.config/blstat/blstat.toml` (on Windows `C:\Users\<you>\.config\blstat\blstat.toml`) or appends stations that are not there yet, keeping your edits and comments. Weak signal? Scan longer: `blstat -scan -scan-time 40s`.

### ⚙️ Config file

```toml
# global defaults, command-line flags override them
scan_time = "20s"
timeout   = "20s"
retries   = 1
soc_warn  = 30      # -check: WARNING below this SOC %
soc_crit  = 15      # -check: CRITICAL below this SOC %

[[station]]
name = "ups"
mac  = "D4:8C:49:1B:52:1E"
grid = true         # per-station -check override: warn when running on battery

[[station]]
name = "router"
mac  = "F0:B4:3D:D4:86:45"
soc_warn = 50
# model = "EB3A"    # only if auto-detection fails
```

Use another file with `-c path/to/blstat.toml`.

## 🩺 Monitoring

`-check` prints one line per station and exits with the worst level:

| Code | Level    | When |
|------|----------|------|
| 0    | OK       | |
| 1    | WARNING  | SOC < `-soc-warn`, or no AC input with `-grid` |
| 2    | CRITICAL | SOC < `-soc-crit` |
| 3    | UNKNOWN  | station unreachable (asleep, out of range, busy) |

```sh
*/5 * * * * out=$(blstat -check -grid) || tgn "$out"
```

## ⚠️ Good to know

- **One BLE client at a time.** While the BLUETTI phone app is connected, blstat cannot connect, and vice versa. blstat always disconnects on exit and on Ctrl+C.
- **EB3A falls asleep** without a charging source and stops advertising; press a button or plug it in. This is why unreachable stations are UNKNOWN, not CRITICAL.
- **ETA** is an estimate from nominal capacity and current net power. Charging ETA is to the SOC upper limit if the station reports one.
- On Linux the adapter must be up (`bluetoothctl power on`); a non-root user needs access to BlueZ over D-Bus.

## 🙏 Credits

Register maps follow [bluetti-bt-lib](https://github.com/Patrick762/bluetti-bt-lib) and the reverse-engineering work of the Bluetti community.

## 📄 License

MIT
