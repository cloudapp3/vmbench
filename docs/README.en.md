# vmbench

**Benchmark everything your VPS provider promised — in one command.**

[![CI](https://github.com/cloudapp3/vmbench/actions/workflows/ci.yml/badge.svg)](https://github.com/cloudapp3/vmbench/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/cloudapp3/vmbench?color=7c3aed&label=release)](https://github.com/cloudapp3/vmbench/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/cloudapp3/vmbench.svg)](https://pkg.go.dev/github.com/cloudapp3/vmbench)
[![VPSHub Benchmarks](https://img.shields.io/badge/VPSHub-Live_Benchmarks-10b981)](https://vpshub.bestcheapvps.org/benchmark)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](../LICENSE)

[简体中文](../README.md) · **English** · [Common Recipes](#common-recipes) · [Dual-Theme Reports & Sharing](#dual-theme-reports--forum-sharing) · [TUI Shortcuts](#interactive-split-pane-tui) · [Commands & Flags](#commands--common-flags) · [Technical Docs](capabilities.md)

![vmbench CLI & Split-Pane TUI Demo](assets/demo-en.gif)

`vmbench` is an all-in-one VPS benchmark toolkit built for people who buy, compare, and share real-world server results. Instead of chaining half a dozen shell scripts together, one static binary answers the six questions you actually care about on a fresh machine:

- **Did the hardware get oversold or throttled?** — Benchmarks single/multi-core CPU, OpenSSL crypto, memory bandwidth, and 4K/1M disk IOPS while checking CPU Steal, Virtio Balloon drivers, and KSM memory merging. When `sysbench` or `fio` isn't available, built-in pure-Go (`builtin-go`) workloads fill in automatically.
- **Is that "premium China route" real?** — Traces return routes across China Telecom, Unicom, Mobile, CERNET, and CSTNET with automatic line detection (`CN2 GIA`, `9929`, `CMIN2`, `4837`, `163`, `CMI`, `CERNET`, `CSTNET`), paired with a China 3-carrier large-packet (`1360B`) latency matrix.
- **How fast is the network under real load?** — Tests peak throughput across Cloudflare, global regional interconnects, China per-carrier nodes, Ookla `speedtest.net`, `speedtest.cn`, or your own `iperf3` server.
- **Is the IP native and clean?** — Verifies RIR registration vs. BGP/Geo location (**Native IP vs. Broadcast IP**), cross-checks Scamalytics fraud score, IPinfo, IP2Location, ASN vs. company usage consistency (Hosting vs. ISP), DNSBL blacklists, and port 25 outbound status.
- **What does it unlock?** — Probes 200+ streaming and AI services (Netflix, Disney+, YouTube, TikTok, ChatGPT, Claude, Gemini, and more) with landing region codes. Reports timeouts separately.
- **Is it safe to share, and will it clutter my box?** — Your machine's public IPv4/IPv6 addresses are redacted automatically across every output, and nothing is uploaded unless you pass `--share` or run `vmbench share`. Static helper binaries stay strictly inside your user cache (`apt`/`yum` stay untouched), and `vmbench uninstall` removes everything cleanly.

![9 Benchmark Dimensions & 3-Stage Zero-Interference Pipeline](assets/checkup-overview-en.png)

## 10-Second Quickstart

![vmbench 3-Step Quickstart Guide](assets/quickstart-guide-en.png)

### 1. One-Line Install (Linux / macOS)

```bash
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash
```

> Installs to `/usr/local/bin/vmbench` as `root`, or `~/.local/bin` for non-root users (SHA-256 verified against `checksums.txt`). On Windows, grab the prebuilt `.zip` from [Releases](https://github.com/cloudapp3/vmbench/releases) and run `vmbench.exe`.

### 2. Run Your First Benchmark

```bash
vmbench                 # Interactive Split-Pane TUI (press r to run; auto-runs CLI benchmark when no TTY)
vmbench run             # Full 9-section benchmark (auto-saved to local history)
vmbench run -q          # Fast 5-section benchmark (Hardware + Native IP + Speed + IP Quality + Unlock)
vmbench run --share     # Full benchmark + live-verified forum Markdown & Retina PNG share card
```

Every run opens with a concise **Benchmark Summary** card so you get the full picture before scrolling into raw tables:

```text
╭─ vmbench Benchmark Summary ──────────────────────────────── v0.17.0 · 38.4s ─╮
│ Host Specs    KVM · 2C AMD EPYC 9654 · 4.0 GB DDR5 · Debian 13               │
│ Benchmarks  ● 1C 3420 events/sec (Flagship) · MC 6790 · RAM 34.0 GiB/s       │
│ Host Health ● Clean · Low CPU steal (0.1%) · No Balloon · KSM disabled       │
├──────────────────────────────────────────────────────────────────────────────┤
│ IP Profile  ● Native IP (HK) · Hosting ASN & Org match · Direct public IP    │
│ CN Routes   ● CT:CN2GIA · CU:9929 · CM:CMIN2 · China Avg 27/30/26ms          │
│ Performance ● Peak 2.48 Gbps↓ / 1.92 Gbps↑ · Scamalytics 0/100 · Port 25 OK  │
│ Media & AI  ● 11/12 unlocked · ✓Netflix[HK] ✓YouTube[HK] ✓Disney+[HK] ✓ChatGPT│
╰──────────────────────────────────────────────────────────────────────────────╯
```

## Common Recipes

| Goal | Command |
|---|---|
| **Full benchmark on a new VPS** (all 9 sections, auto-saved locally) | `vmbench run` |
| **Quick benchmark** (skips China large-packet ping & traceroutes, keeps HW + Unlock) | `vmbench run -q` |
| **Run and generate a verified forum post + PNG card** | `vmbench run --share --tag "HK-EPYC"` |
| **Share the benchmark you just ran** (no file path required) | `vmbench share` |
| **1-second hardware, CPU flags & Balloon/KSM oversell snapshot** | `vmbench sysinfo` |
| **Hardware benchmark only** (CPU + RAM + Disk IOPS) | `vmbench run --only hw` |
| **Streaming / AI unlock + IP reputation only** | `vmbench run --only media,ip` |
| **China return routes + China large-packet latency only** | `vmbench run --only route,ping` |
| **Include China 3-carrier speedtest nodes** | `vmbench run --speed-provider cloudflare,global,china_isp` |
| **Test dual-stack (IPv4 + IPv6) or IPv6-only boxes** | `vmbench run --dual` or `vmbench run -6` |
| **Target specific streaming unlock regions (or all 200+ services)** | `vmbench run --only media --media-set hk,tw,jp,kr` (or `all`) |
| **Save standalone Dual-Theme HTML + forum Markdown locally** | `vmbench run --html report.html --md report.md` |

## Dual-Theme Reports & Forum Sharing

![Dual-Theme HTML & Web Share Report Preview](assets/html-report-preview.png)

- **Automatic IP Redaction by Default**: Public IPv4/IPv6 addresses and matching BGP/DNSBL prefixes are masked across console output, local history, HTML, Markdown, TUI, and shared links. Pass `--redact none` only when you explicitly want unmasked local addresses.
- **1-Click Verified Forum Cards**: Running `vmbench run --share` or `vmbench share` uploads the redacted report to [VPSHub Benchmarks](https://vpshub.bestcheapvps.org/benchmark) and prints:
  - **Bilingual Dual-Theme Web Report** (instant Dracula Dark / Clean Light switch + print-ready view)
  - **Retina PNG Share Card URL**
  - **Ready-to-paste Markdown & BBCode snippets** for LowEndTalk, NodeSeek, and HostLoc (automatically copied to your local clipboard over SSH via OSC 52)
- **Offline Preview & Fallback Chain**: Run `vmbench share --dry-run` to inspect the exact redacted payload offline without touching the network. If the primary hub is unreachable, `vmbench` falls back automatically through `dpaste`, `0x0`, and `paste.rs`.

## Interactive Split-Pane TUI

Run `vmbench` with no arguments in any interactive terminal (supports full mouse navigation, `80×24` compact viewports, and wide 2-column layouts):

| Key | Action |
|---|---|
| `r` | **One-key launch** from the Dashboard using the active preset |
| `p` | Cycle benchmark presets (`full` 9-section / `quick` 5-section) |
| `1` – `9` | Toggle sections on Dashboard/Config, or **jump directly to sections `1–9`** on the Results screen |
| `Tab` / `Enter` | Switch focus between the Summary overview and the section detail card |
| `m` | Export forum-pasteable collapsible Markdown and copy via clipboard/OSC 52 |
| `s` | Save the active report as local JSON + Dual-Theme HTML files |
| `u` | Open confirmation prompt to upload and generate a share link + PNG card |
| `t` / `l` | Cycle across 8 color themes (`t`) or switch English / 中文 (`l`, persisted locally) |
| `?` / `q` | Toggle shortcut help (`?`) or go back / quit safely (prompts before cancelling an active run) |

## Commands & Common Flags

### 6 Core Commands

| Command | Description |
|---|---|
| `vmbench` | Launch interactive Split-Pane TUI (auto-runs full CLI benchmark when invoked without a TTY) |
| `vmbench run [flags]` | Run VPS benchmark (all 9 sections by default with auto local history; add `-q` for quick mode) |
| `vmbench sysinfo [--json]` | Inspect CPU features, memory, disks, NIC driver, BBR, and Balloon/KSM oversell indicators |
| `vmbench share [report.json]` | Upload the latest local report by default (or a specified JSON file) for forum Markdown & PNG card |
| `vmbench history [id \| rm <id>]` | List saved local reports, reopen `<id>` directly, or delete via `rm <id>` |
| `vmbench update` / `uninstall` | `update` self-upgrades in place (`--check` to check only); `uninstall` removes binary, cache, and history (`version` prints version) |

### Common Flags

| Flag | Default | Description |
|---|---|---|
| `-q`, `--quick` | `false` | Fast 5-section benchmark: Hardware, Network Info, Speed, IP Quality, and Streaming/AI Unlock |
| `--only <sections>` | all 9 | Run selected sections only (short aliases: `hw,netinfo,route,ping,speed,ip,reach,mail,media`) |
| `--skip <sections>` | — | Skip selected sections from the active preset |
| `--share` | `false` | Start a live attestation session and upload the finished report for forum Markdown & PNG card |
| `--tag <name>` | — | Attach a label to local history and shared reports (e.g. `"DMIT-HK-Pro"`) |
| `-4` / `-6` / `--dual` | `-4` | Select IPv4-only, IPv6-only, or dual-stack network probing |
| `--speed-provider <list>` | `cloudflare,global` | Speedtest sources: `cloudflare`, `global`, `china_isp`, `speedtest_net`, `speedtest_cn`, `iperf3` |
| `--route-presets <list>` | default CN set | Return-route targets: `gz`, `bj`, `sh`, `cd`, `cernet`, `cstnet` |
| `--media-set <set>` | `globe` | Unlock set: `globe` (core global + AI), `all` (200+ services), or regions `hk,tw,jp,kr,na,eu,ai` |
| `--md <file>` | — | Export collapsible forum-pasteable Markdown report |
| `--html <file>` | — | Export standalone Dual-Theme (Dracula Dark / Clean Light) HTML report |
| `--json-out <file>` | — | Export structured raw JSON report |
| `--redact <ips\|none>` | `ips` | Mask this machine's public IPv4/IPv6 by default (`none` keeps real addresses) |
| `--quiet` / `--lang` | `false` / `auto` | `--quiet` hides live progress panels; `--lang en\|zh-CN` overrides UI and report language |

> Looking for Geekbench 5/6 pinning (`--hardware-tool geekbench`), custom `--iperf-host`, versioned node catalogs (`--node-catalog`), MCP stdio server integration, or CI exit codes? See **[capabilities.md](capabilities.md)**.

## Install, Update, Uninstall & Platform Support

### Additional Install & Self-Update Options

```bash
# System-wide install to /usr/local/bin (invokes sudo only for target writes)
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --system

# Build and install via Go 1.26+ toolchain
go install github.com/cloudapp3/vmbench/cmd/vmbench@latest

# In-place SHA-256-verified self-update from GitHub Releases
vmbench update
vmbench update --check           # check latest release without replacing binary
```

### Clean Uninstall

```bash
vmbench uninstall                # prints removal plan (history, cached tools, config, binary) and cleans up (--yes skips prompt)
# Or run via install.sh to also strip any installer-added shell PATH line:
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --uninstall
```

### Platform Matrix

| Capability | Linux (`amd64` / `arm64` / more) | macOS (`Apple Silicon` / `Intel`) | Windows (`amd64` / `arm64`) |
|---|:---:|:---:|:---:|
| CLI / Split-Pane TUI / HTML / JSON / Share | ✅ Full | ✅ Full | ✅ Full |
| Hardware & Disk Benchmarks | ✅ `sysbench` / `fio` / `openssl` + `builtin-go` fallback | ✅ `openssl` + installed tools / `builtin-go` | ✅ `WinSAT` + `builtin-go` |
| Routing / China Large-Pkt Latency / IP Quality / Unlock | ✅ Full | ✅ Full | ⚠️ Environment & privilege dependent |

> **Zero-Pollution Helper Binaries**: On Linux, missing `fio` or `sysbench` binaries are fetched into your user cache directory and verified against pinned SHA-256 digests. In air-gapped environments or with `--no-tools-fetch`, missing external tools fall back automatically to pure-Go `builtin-go` workloads so hardware sections never come back empty.

## Documentation & Community

- 📖 **Guides & Architecture**: [简体中文主文档](../README.md) · [中文文档索引](README.zh-CN.md) · [Full Capability Reference](capabilities.md) · [Tech Stack](tech-stack.md) · [Changelog](CHANGELOG.md)
- 🌐 **Live Community Reports**: [VPSHub Benchmarks](https://vpshub.bestcheapvps.org/benchmark)
- 🐛 **Issues & Contributions**: [Open an Issue](https://github.com/cloudapp3/vmbench/issues/new) · [Contributing Guide](../CONTRIBUTING.md)
- 💬 **Community Chat**: [VMPulse Telegram](https://t.me/VMPulse)

## License

Released under the [MIT License](../LICENSE).
