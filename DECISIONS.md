# Design decisions

Decisions taken in the Go rewrite. "Upstream" means the original Node s1panel
([tjaworski/AceMagic-S1-LED-TFT-Linux](https://github.com/tjaworski/AceMagic-S1-LED-TFT-Linux)).

## Upstream bugs and quirks

| # | Where | Finding | Decision |
|---|---|---|---|
| U1 | `lcd_device.js` redraw | Chunk offset is a u16 and wraps after chunk 15 | Keep (firmware accepts it) |
| U2 | `lcd_device.js` redraw | The length's low byte (`header[8]`) is the first payload byte, so the first pixel overwrites it. Harmless: both lengths (0x1000, 0x0900) have a zero low byte | Keep the layout, comment in `lcd/protocol.go` |
| U3 | `main.js` | Update regions are not queued while the LCD is busy, and the widget already stored its new value, so the change is lost until the next change | Fix: accumulate dirty rects while busy |
| U4 | `main.js` | Widgets sorted by `id` only on the first screen at startup | Fix: sort every screen by `id` (`theme.Parse`) |
| U5 | `main.js` `fix_rect_bounds` | Only right/bottom edges clamped, negative `x`/`y` pass through | Fix: clamp all edges (`engine.Rect.Clamp`) |
| U6 | `lcd_device.js` refresh | `w`/`h` are u8; regions wider/taller than 255 truncate silently (e.g. a 320×6 landscape strip) | Fix: split to ≤ 255 per side (`engine.Split`) |
| U7 | sensors | Unknown placeholders print the text `null` / `undefined` | Fix: empty string; same for NaN/Inf numbers |
| U8 | `main.js` | Screen with missing/`0` `duration` never rotates | Keep |
| U9 | `main.js` | Screen without `led_config` keeps the previous LED settings | Keep |
| U10 | `doughnut_chart.js` | Border colour is `free` only when set, otherwise Chart.js white | Keep |
| U11 | `main.js` | `led_config.theme: 0` becomes 4 because of `\|\| 4` | Keep (general `\|\|` rule) |
| U12 | `memory.js` | First sample returns zeros | Fix, fixed in `memory.go` |
| U13 | `weather.js` | Location placeholders `{0}`–`{3}` always `n/a` | Fix, not implemented yet |
| U14 | `weather_icon.js` | Temperature icons miss the `wi/` prefix | Fix, not implemented yet |
| U15 | `weather.js` | Forecast date uses the UTC date | Fix: local date + `timezone=auto` |
| U16 | `themes/simple_demo/portrait_simple.json` | Screen 2 widget 15 uses sensor `"rx"`, which doesn't exist (probably `network_enp4s0`); upstream skips it silently | Report only: the theme is not ours. `s1panel check` warns about it |

## Design decisions

| # | Decision | Why |
|---|---|---|
| D2 | Theme numbers decoded as `float64` | JSON numbers may be ints or floats; ids/durations compared as numbers like JS |
| D3 | `OrDefault` generic helper for every upstream `x \|\| def` | Zero value means default, same as JS falsy |
| D4 | `led` is enabled by default (auto device, CH340 ids); `theme`/`intensity`/`speed` have no defaults (see D61); `enabled: false` turns LED control off and the LED API returns 409 | User decision (see D61) |
| D5 | Duration/min-screen comparisons are strict `>` | Matches upstream `elapsed > duration` |
| D6 | Sensor throttle is strict `now - last > rate` | Matches upstream |
| D7 | History pre-filled with `"0"` on first push, values stored as strings | Upstream formats are visible #8) |
| D8 | `FormatNumeric` only replaces `{N}`; `Format` replaces `{key}` with `[A-Za-z0-9_.]` | Upstream sensors use `/{(\d+)}/g`; exec uses named keys |
| D9 | `lcd.Update` refuses invalid sizes instead of truncating | Callers must split first (U6) |
| D11 | Text widget reports `changed` only on first draw or value change | Lets the engine skip LCD updates for unchanged text |
| D12 | LCD worker: single in-flight job, `Submit` returns false when busy (engine keeps the dirty rects) | Matches upstream's busy flag without unbounded queueing |
| D13 | LCD write errors are logged at debug and swallowed | Upstream ignores them; a device reset must not kill the loop |
| D14 | Idle keepalive is a heartbeat every `refresh` with no other I/O | Upstream keepalive behaviour |
| D15 | Engine: screen change (or startup) forces a full redraw and drops pending dirty rects | Whole canvas differs |
| D16 | More than 64 pending dirty rects collapse into one full redraw | 27 redraw reports beat many updates |
| D17 | Orientation report is sent only with the first job | Upstream sends it once at start |
| D18 | Inactive screens' sensors sampled with empty format each step | Keeps history |
| D19 | Wallpaper paths resolve relative to the theme file; load errors logged once, screen drawn without it | Robustness |
| D20 | `render --logical` un-rotates portrait output; default PNG is the device buffer | Debugging both views |
| D21 | LCD over pure-Go usbfs: `DISCONNECT_CLAIM` iface, report id 0 stripped, interrupt OUT endpoint from sysfs `ep_*`, else `SET_REPORT` (0x21/0x09/0x0200) | keeps `CGO_ENABLED=0`. |
| D22 | ioctl numbers computed from struct sizes (`_IOWR('U', n, T)`) | Correct on 32- and 64-bit without per-arch tables |
| D23 | LED serial via termios2 `TCSETS2` + `BOTHER` 10000 baud, raw 8N1, 5 ms between bytes | upstream DELAY |
| D24 | LED frames are sent from their own goroutine; only the newest pending setting is kept and identical consecutive settings are skipped | A frame takes ~25 ms; never block the engine |
| D25 | Missing or unopenable LCD/LED at startup is logged; the daemon keeps rendering |  enabled flags; device reopen with backoff comes with the watchdog |
| D26 | LED auto-detection hints applied in order panel, fixed, lcd-hub, each only if it leaves a candidate; ambiguity is an error, never a guess |  |
| D27 | Reload: sensors diffed by name and type + canonical YAML of their settings; devices reopened only if `lcd`/`led` config changed, else LED default re-sent; fonts cache dropped only if `fonts` changed; current screen id kept |  |
| D28 | Reload runs in the engine goroutine between steps (SIGHUP handled in the same `select`) | Nothing draws half-reloaded |
| D29 | Config `led` default (`led.theme`) is applied at device open and on reload; screen `led_config` overrides it on screen change |  |
| D31 | `cpu_temp` max falls back to 105 °C / 230 °F when hwmon has no `_max` | Upstream renders NaN-driven charts |
| D32 | `cpu_power` keeps energy deltas keyed by powercap path, not index | Zone order can change between reads |
| D33 | `network` collector goroutine starts on first sample, runs at the smallest requested rate (1 s if < 100 ms); unreadable `mtu`/`speed` keep 1500/1000 | ; virtual NICs report no speed |
| D34 | `space` statfs errors render percentages as "" | No fake 0 % |
| D35 | `exec`/`systemd` ported from the JS versions (`sensors/exec.js`, `systemd.js`): same settings (`timeout` in ms, `lines` 0 = all, `services`, `strip_prefix`), placeholders, labels/symbols, min/max. Differences: `exec` runs async (never blocks the engine) and kills the process group on timeout; `systemd` timestamps parsed as local time | Theme/config compatibility |
| D36 | `weather` fixes: local date with `timezone=auto` (upstream used the UTC date), geocode cached on disk, current weather couples min/max to temperature, exponential backoff 30 s → 5 min, 10 s HTTP timeout, no 30-retry permanent stop | Upstream thread died silently after 30 failures |
| D37 | Charts are drawn natively with gg, reproducing the Chart.js geometry (line: `splineCurve` tension 0.1, 3 px border, area to the baseline; bar: bars at x = i/n, 1 px border, zoom crop; doughnut: `getRatioAndOffset` + `_angleBetween` ported, cutout `%` or px) instead of embedding Chart.js | No Node/canvas; pixel parity to be checked in phase 5 |
| D38 | Icons: `icons.dirs` → `icons.cache` → iconify online (background download, `ErrPending` until ready, failures not retried for 5 min, slug validated `[a-z0-9-_]/[a-z0-9-_]`) | A frame never waits on the network; no path traversal |
| D39 | SVG via oksvg/rasterx; root `width`/`height` stripped (iconify sends `1em`, which oksvg renders as nothing) and `currentColor` replaced, uncoloured paths take the fill | Same effect as upstream `replaceRootSVGProperties` |
| D40 | `service_row` and `threshold_doughnut_chart` ported from the JS versions with the same fields and defaults | Theme compatibility |
| D41 | `render` draws twice with `--wait` (default 2 s) in between, so online icons and async sensors (`exec`, `weather`) show up | One-shot command, no running engine |
| D42 | Weather collector aborts in-flight HTTP on `Stop` | Stop/reload no longer waits for the 10 s timeout |
| D44 | `api.listen` does not require `api.token`; with a token, TCP requests need `Authorization: Bearer`, without one TCP is open (warning logged) | User decision |
| D45 | Embedded fonts (`internal/render/embedded`, ~2.6 MB): Liberation Sans in 4 styles (Arial, sans-serif, Helvetica), regular Liberation Mono/Serif, DejaVu Sans/Serif/Sans Mono, EB Garamond 12. Lookup: family in `fonts.dirs` → fallback in `fonts.dirs` → embedded family → embedded fallback → embedded Arial. `check` reports embedded use | Renders anywhere without installed fonts; OFL / Bitstream Vera licences in `embedded/LICENSE.*` |
| D46 | Helvetica maps to Liberation Sans (was FreeSans) | User decision: avoid GPL fonts; Arial-metric compatible |
| D47 | `internal/devices` split: shared helpers in `internal/sysfs` (`Root`, `USBDevice`, `FindUSB`, `ReadUSB`, `HubOf`), `lcd.Find` and `led.Find` next to their drivers, fake tree in `sysfs/sysfstest`. `led` takes the LCD port as a string, so it does not import `lcd` | User decision; each driver owns discover → open |
| D48 | The async LED sender moved from `daemon/ledout.go` to `led/worker.go` (`led.Worker`, `led.NewWorker`, interface `led.Writer`), matching `lcd.Worker` | User decision; each driver owns discover → open → async write |
| D49 | Control API in `internal/api`: Go 1.22 `ServeMux` routes under `/v1`, JSON bodies decoded strictly (unknown fields → 400, 64 KB cap), errors as `{"error","details"}`; the daemon implements `api.Backend` | Small, stdlib only; the same handler serves socket and TCP; fake-backend tests |
| D50 | Every API call runs as a closure on the `Run` goroutine via `d.cmds` (between frames), with a 10 s timeout → 503 | No locks around engine/theme/sensor state; same model as SIGHUP reload |
| D51 | LED precedence goes through `ledMux` (the engine's `LEDSink`); order superseded by D61 | Screen changes while overridden are recorded, so reset shows the right setting |
| D52 | API choices (theme, LED override, rotation pause) live only in memory: a successful reload (SIGHUP or API) or a restart goes back to the config. No state file | User decision |
| D53 | `PUT /v1/theme` takes only a plain name from `themes.dirs` (no `/`, `..`, `.json`) | The API must not load arbitrary files |
| D54 | Unix socket: refuse to replace a non-socket file or a socket another daemon answers on, remove a stale socket, `SetUnlinkOnClose(false)` and remove it on shutdown, mode applied after bind. A reload that changes `api:` restarts the listener (queued after the reply, so the in-flight request is not cut) | Safe restarts; permission control via group |
| D55 | Wrong-method requests get 404 (the catch-all route shadows the mux's 405) | Simpler; clients only see documented routes |
| D58 | `Makefile`: `build` (static, `-X main.version` from `git describe`), `test` (Docker, full), `test-local`, `vet`, `fmt`, `fmt-check`, `check`, `render`, `install`, `clean` | User request; the daemon only builds for Linux so the full suite runs in Docker |
| D59 | `api.listen` is the only address: a path (contains `/`) is a Unix socket, `host:port` is TCP (validated at load). A socket path may end in `:MODE` (3-4 octal digits, ≤ 0777, default 0660); any other colon stays part of the path. `api.socket`, `socket_mode` and `socket_group` removed: the socket gets the daemon user's group (or a setgid directory's), so access is managed with the service's `Group=` | User decision: one endpoint setting, no in-program chown |
| D60 | One binary is daemon and client. No command: probe `api.listen` (500 ms dial); a live daemon makes it a client printing `status`, otherwise it starts the daemon. A command (`status`, `theme`, `led`, ...) is always a client. `--server` / `--client` force the mode; `--listen` overrides `api.listen` for both. `run` and `ctl` subcommands removed; `check`, `render`, `icons`, `version` stay | User decision |
| D61 | LED priority per field (theme, intensity, speed), highest first: API (`PUT /v1/led`, only given fields, patches accumulate) > config `led.theme/intensity/speed` (optional, no defaults) > current screen `led_config` (theme JSON). A field nobody sets keeps the last value sent; nothing set at all = strip untouched. `DELETE /v1/led`, reload and restart drop the API layer; a new engine (theme switch, reload) forgets the old screen layer. `source` reports the layers in use (`api+config`, `screen`, `none`) | User decision: theme JSON is the default, config customises it, API wins; reset = `DELETE /v1/led` |
| D62 | `lcd.refresh` + `lcd.heartbeat` replaced by one `lcd.keepalive` (default 1600ms): max LCD silence before a time-sync packet. Any write counts as activity. Clock resync while busy is a fixed 60s; post-redraw pause min(1600ms, keepalive). Idle check runs every keepalive/8 (max 200ms) so timer jitter cannot double the gap. No compatibility aliases | User decision; the 3.2s gaps caused "Disconnection" |
