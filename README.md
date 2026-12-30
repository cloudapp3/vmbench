# vmbench

**新 VPS 到手，一条命令验明正身。**

[![CI](https://github.com/cloudapp3/vmbench/actions/workflows/ci.yml/badge.svg)](https://github.com/cloudapp3/vmbench/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/cloudapp3/vmbench?color=7c3aed&label=release)](https://github.com/cloudapp3/vmbench/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/cloudapp3/vmbench.svg)](https://pkg.go.dev/github.com/cloudapp3/vmbench)
[![VPSHub 实测广场](https://img.shields.io/badge/VPSHub-实测广场-10b981)](https://vpshub.bestcheapvps.org/benchmark)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**简体中文** · [English](docs/README.en.md) · [常见场景速查](#常见场景速查) · [晒单与双主题报告](#双主题报告与论坛晒单) · [TUI 快捷键](#交互式分屏-tui) · [命令与参数](#命令与常用参数) · [进阶文档](docs/capabilities.md)

![vmbench 终端与分屏 TUI 实测演示](docs/assets/demo-zh.gif)

`vmbench` 是给买 VPS、测线路、在论坛发帖晒单的玩家准备的一键综合测评工具。把过去要装好几个脚本才能看全的指标收进一个零依赖单文件里，直接回答新机到手最关心的 6 个问题：

- **硬件缩水或超售了吗？** — 实测 CPU 单多核、OpenSSL 加解密、内存读写带宽与磁盘 4K/1M IOPS，同步排查 CPU Steal 抢占、Virtio Balloon 气球内存与 KSM 内存合并。缺少 `sysbench` 或 `fio` 时自动切换内置纯 Go（`builtin-go`）测项补齐维度。
- **商家宣传的「精品线路」是真的吗？** — 追踪电信、联通、移动及教育网/科技网真实回程路由，按「精品线路 / 优化线路 / 普通直连 / 绕路线路」四档区分 `CN2 GIA`、`CTG GIA`、`9929`、`CMIN2`、跨网借道、软银/IIJ、`4837`、`163`、`CMI` 与跨洋绕路，搭配 China 三网大包（1360B）延迟矩阵，晚高峰绕路与丢包一目了然。
- **带宽到底能跑多快？** — 支持 Cloudflare、全球多区域互联节点、国内三网、Ookla `speedtest.net`、`speedtest.cn`，或用 `iperf3` 直打你自己的测速端。
- **IP 干不干净、是不是原生 IP？** — 核对 RIR 注册地与 BGP/Geo 归属判定**原生 IP / 广播 IP**，交叉比对 Scamalytics 欺诈分、IPinfo、IP2Location、ASN 与运营主体属性一致性（机房托管 vs 家宽运营商）、DNSBL 黑名单及 25 邮局端口封禁情况。
- **能解锁哪些流媒体和 AI？** — 内置 200+ 流媒体与 AI 平台探测（Netflix、Disney+、YouTube、TikTok、ChatGPT、Claude、Gemini 等），直出可用状态与落地地区代码。超时单独标记。
- **发帖晒单安全吗、会把机器搞乱吗？** — 所有输出默认自动掩码本机公网 IPv4/IPv6；不加 `--share` 绝不联网上传。外部静态工具仅放入当前用户缓存目录，不改系统 `apt`/`yum` 软件包，`vmbench uninstall` 一键全清。

![9 大测评维度与三阶段无干扰流水线](docs/assets/checkup-overview-zh.png)

## 10 秒快速上手

![vmbench 三步上手指南](docs/assets/quickstart-guide-zh.png)

### 1. 一行安装（Linux / macOS）

```bash
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash
```

> root 用户自动安装到 `/usr/local/bin/vmbench`；普通用户安装到 `~/.local/bin`（若首次写入 PATH，按终端末尾提示执行一次 `source` 即可）。Windows 用户直接从 [Releases](https://github.com/cloudapp3/vmbench/releases) 下载对应架构的 `.zip` 解压即用。

### 2. 开跑测评

```bash
vmbench                 # 打开交互式分屏 TUI 面板（按 r 直接开跑；无交互终端时自动跑 CLI 全量测评）
vmbench run             # CLI 全量 9 项测评（买机验机首选，跑完自动存入本地历史）
vmbench run -q          # 快速 5 项必测（硬件 + 原生 IP + 测速 + IP 质量 + 流媒体解锁）
vmbench run --share     # 跑完全量测评并直接生成 NodeSeek / HostLoc 晒单代码与高清长图
```

跑完后终端直接输出一屏白话**测评摘要卡**，核心指标不用翻长表：

```text
╭─ vmbench 测评摘要 ───────────────────────────────────────── v0.17.0 · 38.4s ─╮
│ 机型配置    KVM · 2 核 AMD EPYC 9654 · 4.0 GB DDR5 · Debian 13              │
│ 硬件跑分  ● 单核 3420 events/sec (旗舰单核) · 多核 6790 · 内存 34.0 GiB/s   │
│ 超售测评  ● 干净  未见 CPU 抢占 (0.1%) · 无气球内存驱动 · 未开 KSM 内存合并 │
├──────────────────────────────────────────────────────────────────────────────┤
│ 网络底细  ● 原生 IP (HK) · 机房托管段 (属性一致) · 公网直连                 │
│ 回程线路  ● 电信:CN2GIA · 联通:9929 · 移动:CMIN2 · 全国均值 27/30/26ms      │
│ 综合表现  ● 峰值 2.48 Gbps↓ / 1.92 Gbps↑ · Scamalytics 0/100 · 25端口放行   │
│ 解锁表现  ● 解锁 11/12 · ✓Netflix[HK] ✓YouTube[HK] ✓Disney+[HK] ✓ChatGPT[SG]│
╰──────────────────────────────────────────────────────────────────────────────╯
```

## 常见场景速查

| 你想做什么 | 直接复制这条命令 |
|---|---|
| **新机完整验机**（9 项全跑，自动保存本地历史） | `vmbench run` |
| **快速摸底**（跳过耗时的 China 大包延迟与回程追踪，保留硬件与解锁） | `vmbench run -q` |
| **跑完直接发论坛晒单**（带实时防伪核验签章 + 自动复制发帖代码） | `vmbench run --share --tag "HK-EPYC"` |
| **刚跑完忘了加 `--share`，直接补发最近一次报告**（免填路径） | `vmbench share` |
| **1 秒查看 CPU 指令集与虚拟化超售底细** | `vmbench sysinfo` |
| **只测硬件性能**（CPU + 内存 + 磁盘 IOPS） | `vmbench run --only hw` |
| **只测流媒体 AI 解锁 + IP 风控质量** | `vmbench run --only media,ip` |
| **只看三网回程路由与 China 大包延迟** | `vmbench run --only route,ping` |
| **加测国内三网上下行带宽** | `vmbench run --speed-provider cloudflare,global,china_isp` |
| **探测双栈（IPv4 + IPv6）或纯 IPv6 机器** | `vmbench run --dual` 或 `vmbench run -6` |
| **指定解锁地区（如加测港台日韩全集或全部 200+ 服务）** | `vmbench run --only media --media-set hk,tw,jp,kr`（或 `all`） |
| **同时导出本地双主题 HTML 与论坛折叠 Markdown 文件** | `vmbench run --html report.html --md report.md` |

## 双主题报告与论坛晒单

![双主题 HTML 与在线报告预览](docs/assets/html-report-preview.png)

- **公网 IP 默认脱敏**：无论在终端、本地历史、HTML、Markdown 还是分享链接中，本机公网 IPv4 / IPv6 及关联网段默认自动脱敏，无需担心晒单暴露源站 IP 被打（仅本机自查需保留明文时才显式传 `--redact none`）。
- **一键直贴 NodeSeek / HostLoc**：运行 `vmbench run --share` 或 `vmbench share` 后，默认上传脱敏报告至 [VPSHub 实测广场](https://vpshub.bestcheapvps.org/benchmark)，终端直接返回：
  - **双主题在线报告页**（支持暗色 Dracula / 亮色 Clean 一键切换与打印直出）
  - **Retina 高清 PNG 长图链接**
  - **NodeSeek Markdown 与 HostLoc BBCode 现成发帖代码**（SSH 终端支持通过 OSC 52 自动写入你本地电脑剪贴板，打开论坛直接 `Ctrl+V` / `Cmd+V`）
- **离线预览与多源兜底**：想先看一眼会上传什么内容，执行 `vmbench share --dry-run` 即可零网络本地预览；若主站不可达，自动回退至 `dpaste` / `0x0` / `paste.rs` 纯文本分享链。

## 交互式分屏 TUI

在 SSH 终端直接输入 `vmbench` 即可进入全鼠标 + 键盘支持的交互界面（兼容 `80×24` 小窗口与宽屏双栏布局）：

| 按键 | 作用 |
|---|---|
| `r` | 在首页按当前预设**一键开始测评** |
| `p` | 切换测评预设（`full` 全量 9 项 / `quick` 快速 5 项） |
| `1` – `9` | 在首页/配置页勾选或取消对应模块；在测评报告页**秒跳对应分项详情** |
| `Tab` / `Enter` | 在测评报告页切换「一屏总览」与「分项详情卡」视图 |
| `m` | 导出论坛折叠版 Markdown 并尝试自动复制到剪贴板 |
| `s` | 将当前报告另存为本地 JSON 与双主题 HTML 文件 |
| `u` | 打开上传确认框，一键生成论坛晒单链接与高清卡片 |
| `t` / `l` | 随时循环切换 8 款配色主题（`t`）或中英文界面语言（`l`，自动持久化） |
| `?` / `q` | 查看快捷键帮助（`?`）或返回 / 安全退出（运行中按 `q` 会先弹窗确认并保留已测结果） |

## 命令与常用参数

### 6 个核心命令

| 命令 | 说明 |
|---|---|
| `vmbench` | 启动交互式分屏 TUI（无 TTY 管道/脚本环境下自动执行 CLI 全量测评） |
| `vmbench run [flags]` | 运行综合测评（默认全量 9 项并自动写入本地历史；加 `-q` 运行快速 5 项版） |
| `vmbench sysinfo [--json]` | 快速查看 CPU、内存、磁盘、网卡、BBR 与 Balloon/KSM 虚拟化底细 |
| `vmbench share [report.json]` | 默认直接上传最近一次本地测评报告生成晒单卡片（也可指定历史 JSON 文件） |
| `vmbench history [id \| rm <id>]` | 列出本地历史测评记录、按 ID 重新查看详情，或用 `rm <id>` 删除记录 |
| `vmbench update` / `uninstall` | `update` 原地自升级到最新 Release（`--check` 仅检查）；`uninstall` 干净自卸载（另有 `version` 查看版本号） |

### 常用参数速查

| 参数 | 默认值 | 用途说明 |
|---|---|---|
| `-q`, `--quick` | 关闭 | 快速测评：跑齐硬件、网络身份、测速、IP 质量与流媒体解锁 5 项核心指标 |
| `--only <sections>` | 全部 9 项 | 仅跑指定模块（支持短别名：`hw,netinfo,route,ping,speed,ip,reach,mail,media`） |
| `--skip <sections>` | — | 在当前预设基础上跳过指定模块 |
| `--share` | 关闭 | 开测时建立实时防伪会话，跑完自动上传并打印论坛晒单代码与高清长图 |
| `--tag <name>` | — | 为本次本地历史与在线晒单附加机型备注标签（如 `"DMIT-HK-Pro"`） |
| `-4` / `-6` / `--dual` | `-4` | 指定测试使用的网络协议栈（纯 IPv4、纯 IPv6 或双栈同测） |
| `--speed-provider <list>` | `cloudflare,global` | 测速源组合：`cloudflare`、`global`、`china_isp`、`speedtest_net`、`speedtest_cn`、`iperf3` |
| `--route-presets <list>` | 默认三网代表点 | 回程路由目标集：`gz`、`bj`、`sh`、`cd`、`cernet`、`cstnet` |
| `--media-set <set>` | `globe` | 解锁探测集：`globe`（国际主流 + AI 平台）、`all`（200+ 全量）或地区组合 `hk,tw,jp,kr,na,eu,ai` |
| `--md <file>` | — | 导出适合直接粘贴论坛的折叠详情版 Markdown 报告 |
| `--html <file>` | — | 导出单文件自包含的双主题（暗色/亮色）HTML 报告 |
| `--json-out <file>` | — | 导出完整结构化 JSON 原始报告（供脚本归档或对比） |
| `--redact <ips\|none>` | `ips` | 默认脱敏本机公网 IPv4/IPv6；传 `none` 保留明文地址 |
| `--quiet` / `--lang` | 关闭 / 自动 | `--quiet` 隐藏实时进度框；`--lang zh-CN\|en` 强制切换中英文输出 |

> 需要固定 `--hardware-tool`（如显式跑 Geekbench 5/6、`dd`、`stream`）、自定义 `--iperf-host`、离线节点目录 `--node-catalog`、大模型 MCP 接入或查阅 CLI 退出码？请看完整技术手册 **[docs/capabilities.md](docs/capabilities.md)**。

## 安装、更新、卸载与平台支持

### 更多安装与更新方式

```bash
# 系统级安装（写入 /usr/local/bin，仅在落盘时按需调用 sudo）
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --system

# 使用 Go 1.26+ 源码编译安装
go install github.com/cloudapp3/vmbench/cmd/vmbench@latest

# 原地自升级（自动下载最新 Release 并按 checksums.txt 校验 SHA-256）
vmbench update
vmbench update --check           # 只检查是否有新版本，不替换二进制
```

### 一键干净卸载

```bash
vmbench uninstall                # 预览将清理的历史记录、缓存工具与配置目录，确认后一并删除（加 --yes 免确认）
# 若普通用户安装时自动写过 shell PATH，也可用安装脚本连同 PATH 标记行一起清理：
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --uninstall
```

### 跨平台兼容矩阵

| 能力模块 | Linux (`amd64` / `arm64` 等) | macOS (`Apple Silicon` / `Intel`) | Windows (`amd64` / `arm64`) |
|---|:---:|:---:|:---:|
| CLI / 分屏 TUI / HTML / JSON / 晒单 | ✅ 完整支持 | ✅ 完整支持 | ✅ 完整支持 |
| 硬件算力与磁盘测评 | ✅ `sysbench` / `fio` / `openssl` + `builtin-go` 自动兜底 | ✅ `openssl` + 已装工具 / `builtin-go` | ✅ `WinSAT` + `builtin-go` |
| 三网回程 / China 大包延迟 / 解锁风控 | ✅ 完整支持 | ✅ 完整支持 | ⚠️ 部分底层路由探测视权限与环境而定 |

> **零污染工具获取说明**：Linux 主机若未安装 `fio` 或 `sysbench`，`vmbench` 会自动拉取对应架构的固定版本静态二进制、校验 SHA-256 后存入用户缓存目录；若处于受限离线环境或传了 `--no-tools-fetch`，未就绪的外部工具会自动无缝回退到 `builtin-go` 纯 Go 实现，确保硬件跑分不留空白。

## 文档与社区

- 📖 **进阶与架构文档**：[能力与参数全览](docs/capabilities.md) · [英文说明 (English)](docs/README.en.md) · [产品说明](docs/product.md) · [技术架构](docs/tech-stack.md) · [变更记录](docs/CHANGELOG.md)
- 🌐 **在线实测与排行**：[VPSHub 实测广场](https://vpshub.bestcheapvps.org/benchmark)
- 🐛 **问题反馈与新需求**：[提交 GitHub Issue](https://github.com/cloudapp3/vmbench/issues/new) · [参与贡献 (CONTRIBUTING.md)](CONTRIBUTING.md)
- 💬 **交流群组**：[VMPulse Telegram 社区](https://t.me/VMPulse)

## 许可证

基于 [MIT License](LICENSE) 开源。
