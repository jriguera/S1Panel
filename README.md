# s1panel

Go rewrite of the s1panel project from
[tjaworski/AceMagic-S1-LED-TFT-Linux](https://github.com/tjaworski/AceMagic-S1-LED-TFT-Linux)
(LCD and LED strip of the AceMagic S1 mini PC). Themes are compatible with upstream; the
daemon config is a new YAML file. Licensed under the GPL-3.0, like upstream (see `LICENSE`).

## Example themes

`examples/themes/` has two themes, each with a config in `examples/`:

- `simple_demo` (`examples/simple_demo.yaml`): the upstream demo theme.
- `system` (`examples/system.yaml`): system dashboards (CPU, memory, load, top processes,
  journal, failed units, disks, network, weather) using the sensors described below.

```sh
s1panel --config examples/system.yaml
s1panel render --config examples/simple_demo.yaml --screen 1 --out s1.png
```

Renders of the `system` theme (regenerate with `make render`):

| | | | |
|---|---|---|---|
| [![Date and time](renders/system/s3.png)](renders/system/s3.png) | [![System monitor](renders/system/s12.png)](renders/system/s12.png) | [![Services](renders/system/s6.png)](renders/system/s6.png) | [![Failed units](renders/system/s9.png)](renders/system/s9.png) |
| [![System logs](renders/system/s10.png)](renders/system/s10.png) | [![Filesystems](renders/system/s11.png)](renders/system/s11.png) | [![Network](renders/system/s100.png)](renders/system/s100.png) | |

Linux only. Status: phases 1–4 done. Implemented so far:

- `src/internal/lcd`, `src/internal/led`: protocol packet builders (pure functions, golden tests)
- `src/internal/theme`: theme loading (screens and widgets sorted by `id`, raw widget JSON kept,
  JS `||` defaults via `OrDefault`)
- `src/internal/config`: strict YAML config with defaults (LED control on by default, `led.enabled: false` to disable)
- `src/internal/sensors`: registry, throttle, history, `{N}` formatting, `clock`, `calendar`,
  `cpu_usage`, `cpu_temp`, `cpu_power`, `memory`, `space`, `network`, `exec`, `systemd`, `weather`,
  `uptime`, `load`, `top_procs`, `journal` (see [Sensors added](#sensors-added))
- `src/internal/engine`: update regions (clamp, portrait translate, ≤2048 px / ≤255 per side),
  screen rotation, engine loop (`Step`: rotate, sample, draw, dirty rects, flush, LED)
- `src/internal/render`: CSS colours/fonts, canvas (portrait transform), RGB565
- `src/internal/widgets`: registry, `text`, `custom_bar`, `line_chart`, `bar_chart`, `doughnut_chart`,
  `threshold_doughnut_chart`, `image`, `iconify`, `weather_icon`, `service_row`
- `src/internal/icons`: icon resolver (dirs → cache → iconify online), `s1panel icons list|fetch`
- `src/internal/lcd`: worker (single in-flight job, heartbeat, idle keepalive), usbfs device (Linux)
- `src/internal/led`: termios2 10000 baud serial port (Linux)
- `src/internal/sysfs`: shared sysfs USB helpers; `lcd.Find` / `led.Find` do the LCD and LED tty auto-detection
- `src/internal/daemon`: startup, SIGHUP reload (sensor diff, keep screen), SIGINT/SIGTERM
- `src/internal/api`: control API (HTTP/JSON on a Unix socket or TCP, optional bearer token), client
- one binary for daemon and client (see below), plus `s1panel check` (incl. fonts and device resolution),
  `s1panel render --screen N --out x.png [--logical]`, `s1panel icons`, `s1panel version`

Not yet: device reopen watchdog, full pixel parity with the Node version.

## Upstream compatibility

Checked against [tjaworski/AceMagic-S1-LED-TFT-Linux](https://github.com/tjaworski/AceMagic-S1-LED-TFT-Linux)
up to `c6491eb` (#63, 2026-06-10): upstream themes load unchanged. #63's per-screen
`"enabled": false` is supported: the screen is skipped in the LCD rotation.

There is no GUI editor to build screens like upstream's web interface (`s1panel/gui`).
Themes are JSON files: edit them by hand, use the upstream editor to design them, or
preview them with `s1panel render`.

## Sensors added

New sensors and options, all read from `/proc` and `/sys` unless noted:

| Sensor | Config | Tokens |
|---|---|---|
| `uptime` | — | `{0}` `2 days, 0 h, 46 min`, `{1}` `2d 0h`, `{2}` seconds |
| `load` | `history` (16), `interval` (`5m`) | `{0}` `{1}` `{2}` load 1/5/15, `{3}` load5 history |
| `top_procs` | `count` (10) | `{N.pid}` `{N.name}` `{N.cpu_pct}` `{N.mem_pct}`, `{rows}`; CPU % is current, like `top` |
| `journal` | `lines` (33), `exclude` (identifiers) | `{N}` message N, `{lines}`; uses `journalctl -o json` |

New options on existing sensors:

- **`network` `interface: auto`** (also the default when `interface` is not set): follows the
  interface of the default route (lowest metric; IPv6 default route, then the first physical
  interface that is up, as fallbacks). The sensor is named `network_auto` and `{0}` shows the
  interface in use. If it changes, the counters reset so the graphs don't show a fake spike.
- **`network` named fields**: `{state}` `{mac}` `{ipv4}` `{prefix}` `{netmask}` `{cidr}`
  `{gateway}` `{ipv6}` `{speed}` `{mtu}` (`-` when unknown), next to the numeric `{0}`…`{18}`.
- **`systemd` `failed: true`**: lists the failed units instead of `services`. Both modes accept
  `{rows}` and `{N.field}`: `service`, `unit`, `status`, `symbol`, `label`, `code`, `message`,
  `unit_file`, `unit_file_symbol`, `since`, `elapsed`, `description`, `sub_state`, `result`.

## Build and test

```sh
make help         # list targets
make build        # static linux/amd64 binary in bin/s1panel
make test         # vet + race tests + build, in Docker (the daemon needs Linux)
make test-local   # OS-independent packages on this machine
make check        # fmt-check + vet + test
make render       # regenerate renders/ from examples/system.yaml and examples/simple_demo.yaml
```

## Daemon or client

The same binary is the daemon and its client. `api.listen` is a socket path (contains a
`/`, e.g. `/run/s1panel/api.sock` or `./api.sock`) or `host:port` for TCP.

- `s1panel` with no command: if a daemon answers on `api.listen`, print its status
  (client); otherwise start the daemon.
- `s1panel COMMAND ...`: always a client.
- `--server` / `--client` force the mode. `--listen ADDR` overrides `api.listen`,
  `--token T` (env `S1PANEL_TOKEN`, default `api.token`) is sent as a bearer token,
  `--json` prints raw replies.

## Control API

| Method | Path | client command |
|---|---|---|
| GET | `/v1/status` | `status` |
| GET | `/v1/themes` | `themes` |
| GET / PUT `{"name"}` / DELETE | `/v1/theme` | `theme [get\|set NAME\|reset]` |
| POST | `/v1/reload` | `reload` (same as SIGHUP, errors returned as 422) |
| GET / PUT `{"theme","intensity","speed"}` / DELETE | `/v1/led` | `led [get\|set --theme T --intensity N --speed N\|reset]` |
| POST | `/v1/screens/next` | `next` |
| PUT `{"paused"}` | `/v1/screens/rotation` | `pause`, `resume` |
| GET | `/v1/screen.png` | `screenshot -o FILE` |

Errors are `{"error": "...", "details": [...]}` with 400 (bad input), 401 (token),
404, 409 (`led.enabled: false`), 422 (theme/config invalid; the old one keeps running),
503 (daemon busy).

### LED priority

Each LED field (theme, intensity, speed) comes from the first source that sets it:

1. **API** — `s1panel led set ...` (only the flags given). Kept until `s1panel led reset`,
   a reload or a restart.
2. **Config** — `led.theme`, `led.intensity`, `led.speed` (each optional).
3. **Theme JSON** — the current screen's `led_config`.

Fields nobody sets keep their last value; with nothing set at all, the strip is not touched.
`s1panel led reset` (`DELETE /v1/led`) re-applies config, then theme. `led get` shows the
sources in use, e.g. `api+config`.

```sh
s1panel                     # daemon, or status if one is running
s1panel theme set system
s1panel led set --theme breathing --intensity 3
s1panel pause && s1panel next && s1panel screenshot -o now.png
s1panel --listen 192.168.1.5:8686 --token T status
```
