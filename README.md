<div align="center">

# 🖥️ Datalix Bot

**Discord bot & monitoring daemon for [Datalix](https://datalix.de) servers.**
Control, inspect and watch your KVM/Gameserver services right from Discord —
power actions, live stats, traffic graphs, backups, rDNS, DDoS alerts and a
self-updating status dashboard.

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![discordgo](https://img.shields.io/badge/discordgo-v0.28-5865F2?logo=discord&logoColor=white)
![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux-555)

</div>

---

## ✨ Overview

Two small Go programs over one shared core:

| Program | What it does |
|---|---|
| 🤖 **bot** (`cmd/bot`) | Slash commands to control & inspect your services — all replies are **private (ephemeral)** and rendered as clean embeds. |
| 📡 **monitor** (`cmd/monitor`) | Polls every service and posts **status changes**, **DDoS incidents** and **threshold alerts** to Discord channels. |

Both **discover your services automatically** from the Datalix API using a single
account token — no manual service list to maintain.

> **Origin:** a from-scratch Go rewrite of an older pile of Python scripts. The
> response shapes here are verified against Datalix's official OpenAPI spec
> ([apidoc.datalix.de](https://apidoc.datalix.de/)) and the live API — the live
> API additionally returns some fields the spec omits, which the bot renders
> when present.

---

## 🎮 Features

**Server control** (owner-gated, capability-aware)
- ▶️ `start` · ⏹️ `stop` · 🔌 `shutdown` · 🔄 `reboot` · ⏏️ `forcestop` (hard kill)
- 🔧 `reinstall` with live OS list + confirmation + **live progress**
- 💾 `backup` list / create / restore / delete / rename / lock / unlock / cancelplanned — with **live status** & lock-against-auto-deletion
- 🆘 `rescue` (boot rescue system) · 🔑 `resetpassword` — both with confirmation
- 🏷️ `hostname` (set / reset) · ✏️ `rename` (service display name)
- 🧰 `hardware` info + UEFI/TPM toggle, CPU type & uplink
- ⏰ `cron` list / add / delete · 🔑 `sshkey` list / add / delete
- 📀 `iso` list / add / mount / unmount / delete (unmount also leaves rescue)

**Inspection**
- 📊 `status` — rich embed: state, hardware (CPU/RAM/Disk/Uplink/OS), location,
  node, runtime, price, live load, and warnings (ports blocked, maintenance,
  rescue, traffic limit, lock). Owners get one-click **power buttons** under it.
- 📈 `live` — real-time CPU/RAM/network with a **self-updating chart**
- 📊 `traffic` — usage vs. limit + a **per-day bar chart**
- 🌐 `ip` — IPv4 (with rDNS) and IPv6
- 🛡️ `ddos` — DDoS incident log
- 🔔 `notify` — toggle DDoS/traffic e-mail alerts per service
- 🗄️ `services` · 👤 `account` (overview / invoices / credit / orders)

**Automation & overview**
- 🌐 `rdns` — set reverse DNS (IPv4; IPs auto-suggested per service)
- 📌 `dashboard` — a public **live status board** that updates itself every 60 s
  and survives bot restarts

**Monitor**
- Status-change notifications with a debounce (flap protection) and "back online"
  recovery messages
- DDoS incident alerts
- One-shot threshold alerts: low remaining runtime, traffic limit reached, service
  locked, **rescue active**, **ports blocked**, **maintenance planned** (each fires
  once per episode and re-arms when the condition clears)
- Per-service e-mail notification toggles via the bot's `/notify`
- Persistent state → no duplicate notifications after a restart

Interactions that depend on a documented feature flag (`hardware`, `backup`,
`ip`) are **capability-checked** against the service's `display` object, so the
bot only offers what a given service actually supports. Power and DDoS actions
aren't gated on undocumented flags — the API is the final judge there.

---

## 🚀 Quick start

> Requires **Go 1.26+**. From the `go/` directory:

```bash
# 1. configure
cp config.example.toml config.toml      # then fill in the values

# 2. build
go build -o bin/ ./...

# 3. run
./bin/bot          # the Discord bot
./bin/monitor      # the monitoring daemon
```

Working on the code? The usual checks (run from `go/`):

```bash
gofmt -l .         # must print nothing
go vet ./...
go test ./...      # charts, date formatting, token redaction, FlexBool
```

You need:
- A **Discord bot token** (invite the bot with the `bot` + `applications.commands`
  scopes and give it *View Channel / Send Messages / Embed Links* where it posts).
- A **Datalix account API token** (Customer panel → API).
- Your Discord **user ID** (owner) and **guild ID** (for instant slash-command
  registration).

---

## ⚙️ Configuration

One strict TOML file (`config.toml`). Unknown keys are rejected to catch typos.
Every option is documented inline in
[`go/config.example.toml`](go/config.example.toml).

```toml
[log]
level = "info"          # debug | info | warn | error
file  = ""              # empty = stderr, otherwise a log file path

[bot]
token     = "DISCORD_BOT_TOKEN"     # Discord identity — used by bot AND monitor
api_token = "DATALIX_ACCOUNT_TOKEN" # discovers & controls all your services
owner_id  = "771860763747942483"    # who may run protected commands
guild_id  = "887416979047202856"    # empty = global (up to 1 h to roll out)

[monitor]
poll_interval_seconds  = 24
state_file             = "monitor-state.json"
channel                = "1139948214120886292"  # status-change channel (all services)
alerts_channel         = ""                      # DDoS/threshold ("" = channel)
alert_days_left        = 5                       # warn at ≤ N days (0 = off)
alert_on_traffic_limit = true
alert_on_locked        = true
alert_on_rescue        = true                    # rescue active (omit = on)
alert_on_portblock     = true                    # ports blocked (omit = on)
alert_on_maintenance   = true                    # maintenance planned (omit = on)
stable_threshold       = 2                       # equal polls before announcing
```

The monitor reuses `bot.token` (to post via the bot identity) and `bot.api_token`
(to discover/poll services) — only the channel(s) and thresholds are
monitor-specific.

> **Heads-up on alert defaults:** `alert_on_rescue`, `alert_on_portblock` and
> `alert_on_maintenance` default **on** (omit them to keep them on). The two
> older flags `alert_on_traffic_limit` and `alert_on_locked` are plain booleans,
> so they default **off** — set them to `true` explicitly to enable them.

---

## 🤖 Commands

All command replies are **ephemeral** (only you see them). `Owner` = restricted to
`bot.owner_id`. `Capability` = checked against the service's `display` flags first.

| Command | Owner | Capability | Description |
|---|:---:|:---:|---|
| `/start` `/stop` `/shutdown` `/reboot` `/forcestop` | ✅ | — | Power actions (forcestop = hard kill) |
| `/reinstall <os> [service]` | ✅ | `hardware` | Reinstall (OS autocomplete, confirm, live progress) |
| `/backup list\|create\|restore\|delete\|rename\|lock\|unlock\|cancelplanned` | list: – / rest: ✅ | `backup` | Manage backups (live status, lock against auto-deletion) |
| `/rescue [service]` | ✅ | — | Boot into the rescue system (confirm; reboots) |
| `/resetpassword [service]` | ✅ | — | Reset the root/admin password (confirm) |
| `/hostname [hostname] [reset] [service]` | ✅ | — | Set or reset the system hostname |
| `/rename <name> [service]` | ✅ | — | Rename the service (panel display name) |
| `/hardware info\|uefi\|tpm\|cputype\|uplink` | info: – / set: ✅ | — | Hardware specs; toggle UEFI/TPM, set CPU type / uplink |
| `/cron list\|add\|delete` | list: – / rest: ✅ | `cron` | Manage cron jobs |
| `/sshkey list\|add\|delete` | list: – / rest: ✅ | — | Manage SSH keys |
| `/iso list\|add\|mount\|unmount\|delete` | list: – / rest: ✅ | — | Custom ISOs (unmount also leaves rescue) |
| `/rdns <service> <ip> <hostname>` | ✅ | `ip` | Set reverse DNS (IPv4) |
| `/status [service]` | – | — | Full status embed + owner power buttons |
| `/live [service]` | – | — | Real-time CPU/RAM/network + self-updating chart |
| `/traffic [service]` | – | — | Usage vs. limit + per-day chart |
| `/ip [service]` | – | `ip` | IPv4 (with rDNS) + IPv6 |
| `/ddos [service]` | ✅ | — | DDoS incident log |
| `/notify <type> <enabled> [service]` | ✅ | — | Toggle DDoS/traffic e-mail notifications |
| `/services` | – | — | List all discovered services |
| `/account info\|invoices\|credit\|orders` | ✅ | — | Account overview, invoices, credit log, orders |
| `/dashboard` | ✅ | — | Post a self-updating status board in the channel |
| `/ping` | – | — | Bot latency |

The optional `service` argument has **live autocomplete** (by hostname); omit it
to target the first service.

---

## 🏗️ Architecture

```
go/
├── cmd/
│   ├── bot/         # Discord bot: commands, autocomplete, buttons, charts, dashboard
│   └── monitor/     # polling daemon → status/DDoS/threshold alerts to channels
└── internal/
    ├── datalix/     # API client (form-encoded POST, retry/backoff, token redaction) + types
    ├── render/      # shared discordgo embeds (status, branding, notices, colors)
    ├── config/      # strict TOML loader
    ├── state/       # atomic, persistent monitor state
    └── applog/      # slog logger from config
```

A few deliberate design points (see [`CLAUDE.md`](CLAUDE.md) for the full picture):

- **Auto-discovery:** one account token → `/service/list`; both programs build
  their service set live.
- **Capability gating:** the API's `display` object tells us which actions each
  service supports; the bot gates on the documented flags and otherwise falls
  back to letting the API reject an unsupported action.
- **API quirks handled centrally:** POST bodies are form-urlencoded (not JSON),
  numbers/booleans/lists arrive in inconsistent shapes (`FlexFloat`/`FlexBool`/
  `decodeList`), and tokens are redacted from all logs/errors.
- **Resilient bot:** every interaction handler runs under `recover()`; destructive
  actions require confirmation and then report live progress.

---

## 🔒 Security

- **Secrets stay out of the repo.** `config.toml`, the monitor state and the
  dashboard pointer are **git-ignored**; never commit your tokens.
- **Tokens are redacted everywhere.** The `token=` query parameter (and the
  apikey embedded in `/user/apikey/<key>`) is stripped to `token=***` from every
  log line and error message — including transport-level errors (timeouts, DNS,
  connection failures), where Go would otherwise embed the full request URL.
- **Mutations are owner-gated.** Every state-changing command, every confirm/power
  button and all account/billing commands check `bot.owner_id`; an empty owner
  means nobody may run them.
- **Read commands are open to the guild.** `/status`, `/live`, `/traffic`, `/ip`,
  `/services`, the dashboard and the `list` subcommands (plus their autocomplete)
  are intentionally **not** owner-gated, so anyone in the server can see hostnames,
  IPs, SSH-key fingerprints, cron jobs and stats. Run the bot in a **private,
  trusted guild** — or lock the commands down with Discord's per-command
  permissions.
- **Sensitive replies are private.** All bot replies are **ephemeral**; a reset
  password is spoiler-tagged, and `/account` (support-PIN, masked e-mail) is
  owner-only. Local files (logs, dashboard state) are created `0o600`.
- **rDNS is IPv4-only.** Datalix exposes no API to set IPv6 rDNS (panel-only).

---

## 🧰 Tech stack

[Go](https://go.dev) · [discordgo](https://github.com/bwmarrin/discordgo) ·
[BurntSushi/toml](https://github.com/BurntSushi/toml) ·
[go-chart](https://github.com/wcharczuk/go-chart)

## 🤝 Contributing

Issues and pull requests are welcome. If you use AI, please read [AI_POLICY.md](AI_POLICY.md) first.

## 📄 License

Released under the [MIT License](LICENSE).

<div align="center"><sub>Made with ❤️ for Datalix servers.</sub></div>
