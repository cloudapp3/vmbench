# vmbench 中文说明

vmbench 是一个 Go 编写的跨平台 VPS / 主机测评工具，提供 CLI、TUI、版本化网络节点、JSON/HTML、体检（checkup）报告和本地历史能力。

## 最新梳理

- [最新技术与产品梳理](current-state.md)
- [产品说明](product.md)
- [技术栈](tech-stack.md)
- [TUI 设计](tui-design.md)
- [变更记录](CHANGELOG.md)

## 产品原则

- 输出原始指标，原始指标是唯一事实来源
- 保留结构化错误，便于自动化系统判断工具缺失或网络受限
- IP Quality 的 0-100 风险评分属于业务诊断，不等于 benchmark 总分
- 综合评估是独立派生层：`vmbench score` 用版本化基线做确定性评分（同输入 ⇒ 同输出），不修改原始报告

## 快速开始

```bash
# 一键安装（Linux / macOS，从 GitHub Releases 下载并校验 SHA-256），
# 并把安装目录加入当前 shell 的 PATH
VMBENCH_BIN_DIR="$(
  curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --print-install-dir
)" && export PATH="$VMBENCH_BIN_DIR:$PATH"

# 默认进入 TUI
vmbench

# CLI 硬件测评（不带 preset/only/skip 时只跑 hardware）
vmbench --json-out report.json --html report.html
vmbench --filter 'sysbench|fio|OpenSSL'
vmbench --hardware-tool sysbench,openssl,fio,dd

# VPS 综合测评（preset 或 only/skip 选择 section）
vmbench --preset quick
vmbench --preset website --json-out checkup.json --html checkup.html
vmbench --markdown checkup.md   # 论坛直贴 markdown（流媒体折叠、已脱敏）
vmbench --only ping,mail
vmbench --only hardware --hardware-tool dd,stream,mbw
vmbench --node-catalog auto --node-revision 2026-07-13.1 --save-history
vmbench --quiet --json-out checkup.json

# 派生评估（版本化基线，确定性评分）
vmbench score report.json

# 分享（显式触发：投影已脱敏报告并上传，返回链接）
vmbench share report.json --dry-run    # 只看 payload 与脱敏清单，零网络
vmbench share report.json              # 上传 dpaste（默认），打印 URL
vmbench share report.json --provider dpaste,0x0   # 显式 fallback 链

# 节点目录
vmbench nodes list --node-catalog embedded
vmbench nodes health --node-catalog auto --ip-family v6
```

安装目录自动选择：已有安装（`~/.local/bin`、`~/bin`、`/usr/local/bin`）优先复用；root 安装使用 `/usr/local/bin`；普通用户优先选择已在 `PATH` 中的 `~/.local/bin` 或 `~/bin`。自动装到主目录且该目录不在 `PATH` 时，安装脚本会把一条幂等的 `export PATH=...` 追加到当前 shell 的启动文件（`.zshrc`、`.bashrc` 或 `.profile`）并打印精确的 reload 命令；其他 shell 只给警告。其他 flags：`--dir PATH` 自定义目录（绝不改 shell 启动文件，只打印 PATH 提示）、`--system` 系统级安装（仅在需要时用 sudo 检查和写入目标）、`--version vX.Y.Z` 固定版本、`--no-modify-path` 不动启动文件、`--print-install-dir` 供脚本读取安装目录、`--skip-verify` 跳过校验；`VMBENCH_INSTALL_DIR` 等价于 `--dir`。

卸载：

```bash
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash -s -- --uninstall
```

会移除二进制、平台数据目录（Linux `~/.local/share/vmbench`，macOS `~/Library/Application Support/vmbench`，含全部本地历史报告）、TUI 偏好配置目录（Linux `~/.config/vmbench`；macOS 上位于数据目录之内）、手动创建的 `vmbench` systemd/launchd unit，以及安装脚本自己写入的 `# vmbench user install` PATH 条目。手写的 PATH 行与自定义 `VMBENCH_HISTORY_DIR` 下的报告会保留；root 系统级安装请用 `sudo bash -s -- --uninstall`。

已安装的二进制也可以自卸载：`vmbench uninstall` 先打印删除计划（历史报告条数、已获取的静态工具、TUI 偏好、数据目录与二进制本体），终端确认后按「目录 → 二进制」顺序删除；任一项失败即保留二进制，卸载可安全重跑。shell 启动文件与 systemd/launchd 服务的清理仍归 `install.sh --uninstall`——它探测到该子命令时会委托二进制卸载，再接管服务停止与 PATH 条目清理。参数：`--dry-run` 只打印计划，`--yes` 跳过确认，`--json` 输出结构化计划/结果。

其他安装方式（固定版本、自定义目录、Windows、`go install`、源码构建）：源码方式可用 `go install github.com/cloudapp3/vmbench/cmd/vmbench@latest`，或本地构建 `go build -o vmbench ./cmd/vmbench`（项目验证脚本 `./sh/build.sh` 使用 CGO_ENABLED=0，输出到临时目录，可用 `VMBENCH_OUTPUT_DIR` 覆盖）；完整说明见[英文 README](README.en.md) 的 Install 一节。

`vmbench` 一个命令同时覆盖硬件基准与 VPS 综合测评：不带 `--preset` / `--only` / `--skip` 时只编排外部工具硬件基准（等价 v0.7.0 的 `vmbench run`），preset 或 `--only` 选择网络 section 后走综合测评（原 `vmbench suite`）；路由、测速、IP 质量等网络诊断都在同一命令面上。workload 始终串行隔离执行，线程数与队列深度由外部工具参数定义。

## 界面语言

CLI、TUI 与 console/HTML 报告标签支持英文与简体中文；新增语言只需在 `i18n/messages/` 下新增消息目录。

选择优先级：`--lang` 参数（所有子命令）> `VMBENCH_LANG` 环境变量 > TUI 配置文件（`~/.config/vmbench/config.json`）的 `lang` 字段 > 系统 locale（`zh*` 自动归一到 `zh-CN`）> 英文；未知取值回退英文并提示一次。

```bash
vmbench --help                       # 跟随系统 locale
VMBENCH_LANG=zh-CN vmbench --help    # 强制中文
vmbench tui --lang en                # 单次指定英文
```

JSON 字段名、状态枚举 token（`ok`/`fail`/...）、checkup section ID、workload 名称（与 `--filter` 匹配耦合）以及适配器错误信息在任何语言下保持英文；翻译只发生在渲染层。

## 体检 sections

| Section | 说明 |
|---|---|
| `hardware` | CPU / 内存 / 磁盘外部工具测评 |
| `network_info` | 虚拟化、公网 IPv4/IPv6、ASN/provider/location、保守 NAT 证据 |
| `route` | 版本化三网/成都/CERNET/CSTNET/IPv4/IPv6 回程路由，保留是否到达目标的证据 |
| `ping` | 同一节点目录上的 TCP 延迟 / jitter / loss / connection state |
| `speed` | Cloudflare / Speedtest.net / Speedtest.cn / iperf3 |
| `ip_quality` | IP reputation / DNSBL / 邮件端口风险诊断 |
| `reachability` | 网站 HTTPS 与 Telegram DC TCP 可达性、latency/status/error |
| `mail` | 顺序探测邮件端口，区分 open/refused/timeout/error |
| `media` | 流媒体 / AI 服务解锁检测 |

体检 speed 默认只启用 Cloudflare。体检只有每个 enabled section 都是 `ok` 时成功；enabled 的空状态、`skipped`、`partial`、`error` 都使 CLI 返回非零，disabled 才只发 skip event。多个 speed provider 的顶层 summary 使用 `aggregation=best_per_metric`，下载、上传和延迟可能来自不同 provider。

默认 timeout 为 5 分钟：hardware 按 workload 应用，其余网络 section 各自派生 timeout context。体检 CLI 默认在 stderr 实时显示每个 section 的 running/最终状态；`--quiet` 关闭进度，但不改变 Console/JSON/HTML 报告。

TCP Ping 将连接成功和 TCP RST/refused 都视为收到目标响应，计入 RTT/received 而不算丢包；`connection_state` 为 `open|refused|mixed|no_response`，真正 timeout/无响应才计入 loss。全部目标失败仍保留逐目标结果并返回聚合错误。Route 结果记录 `resolved_target`、`destination_reached` 和 `status=ok|partial|error`：有有效 hop 但没有到达解析目标时是 `partial`。Mail 对 8 个内置端口顺序连接，逐项状态为 `open|refused|timeout|error`；DNS 失败保持为探测 `error`，Compare 只使用 `open` 连接延迟。选择 iperf3 provider 却没有可用 host 也会直接失败。

常用参数：

```bash
vmbench --preset full|quick|website|proxy|mail
vmbench --only ping,mail
vmbench --skip media
vmbench --ip-version v4|v6|dual
vmbench --redact ips|none
```

网络节点来自版本化 catalog。`--node-catalog` 支持 `embedded`、`auto` 或 JSON 路径；`--node-revision` 固定精确 revision，不匹配时在 probe 前失败。`auto` 每次尝试自动拉取（HTTPS + 严格 schema 校验 + 镜像链，最多约 5 秒），任何失败静默回退已验证缓存→embedded，不产生 warning。`vmbench nodes verify/update` 使用调用方显式提供的 Ed25519 公钥和 detached signature；`nodes health` 进行有界可用性检查。

报告默认脱敏：本机公网 IPv4/IPv6 会在全部出口（Console/JSON/HTML/markdown/历史/TUI/MCP）被一致替换为文档保留段占位地址（`203.0.113.x` / `2001:db8::x`），内嵌该地址的 BGP/CIDR 网段与反向 DNSBL 标签一并替换；内网 IP、hostname、路由 hop、远端节点 IP 保留。`--redact none` 可保留真实地址（CLI 会输出分享警告）；TUI 与 MCP 恒为脱敏。

`--markdown report.md` 导出论坛直贴版式：每个 section 一个 `##` 标题 + 围栏代码块内的 textgrid 等宽表格（CJK 对齐，任意渲染器不乱版式），流媒体折叠为每区域计数 + 仅异常项，头部引用行带版本/UTC 时间/catalog revision 溯源。与 JSON/HTML 同源同脱敏，不嵌评分。另：Linux 上 geekbench 低内存（RAM < 1 GiB 且 RAM+swap < 1.5 GiB）时 CLI 会提示为本轮创建临时 swapfile（`--auto-swap` 免确认），结束后自动移除。

## 分享（share）

`vmbench share <report.json|->` 把保存的 run/体检报告投影成可直贴的 payload，并且只有执行该子命令时才会上传、返回链接：

- payload 复用 `--markdown` 投影（`--format json` 则是脱敏后报告 JSON 本体），尾部追加一行"由 vmbench share 生成 · 实际脱敏了什么"的尾注——只陈述真实发生的事，不伪造声明
- 显式授权：基准运行、TUI、MCP 都不会调用 share，零默认上传
- 脱敏在报告层 IP 掩码之上额外掩掉结构化 hostname（`--format json` 可见）；`--redact none` 保留真实地址并打印警告
- `--dry-run` 只打印 payload 与脱敏清单，零网络；`--save-payload FILE` 以 0600 原子保存一份与上传字节完全一致的副本
- provider：`dpaste`（默认）、`0x0`、`paste_rs`、`custom`（需 `--share-endpoint`，仅 https）；fallback 链用户显式指定（如 `--provider dpaste,0x0`），仅网络错误或 5xx 才试下一家，同一 payload 最多成功上传一次
- payload 超过 512 KiB 直接拒绝并给出收敛建议（`--format text`、流媒体折叠），绝不静默截断

## TUI

直接运行：

```bash
vmbench
```

Dashboard 支持：

- 单一"运行评测"入口：先进入 ECS 式垂直勾选清单——首行「开始评测」光标默认停留（打开页面直接回车即跑），9 个测试项默认全勾、一行一项（`空格`/`回车` 勾选，`1-9` 数字键快切），开始行实时显示启用项数与按历史均值估算的总时长
- 高级参数（迭代次数 / IP 版本 / 超时 / 节点目录）收进底部可展开的「高级设置」行，`←→` 循环改值；硬件工具、workload 过滤、providers/route/media/IP 来源等细节不再暴露，自动采用与 CLI/MCP 相同的文档化默认值；启动时若生效 section 恰好只有 hardware 则产出 run 报告，否则产出体检报告（与 CLI 同一规则）
- 打开系统信息
- 报告历史：浏览 `--save-history` 保存的本地记录（时间/类型/标签/ID），回车打开 run 结果页或体检报告页查看，`Esc` 逐级返回；空态提示如何保存第一条报告
- Running 页按 runKind 分流：硬件基准显示迭代迷你条、采样进度与完成后按墙钟外推的 ETA，体检显示 section 网格与已耗时；Results 三视图（卡片/分组/平铺）+ `d` 进单 workload 详情（指标/采样/错误/原始输出）
- 首页 System 卡片异步显示公网 IPv4/IPv6 与 ASN 归属（启动即探测，离线静默隐藏；展开系统信息另见国家与运营商）
- 全页滚动（`PgUp/PgDn`、`Home/End`、鼠标滚轮）、`?` 帮助页、Dashboard 菜单支持鼠标点击
- 按 `t` 循环切换 8 种颜色主题，退出后持久化到本地配置

## 外部工具策略

硬件测评只调度外部工具：

- Linux 默认：`sysbench` / `openssl` / `fio`
- macOS 默认：`openssl`
- Windows 默认：`winsat`
- `dd`：可选磁盘顺序写/读；Linux read 使用 `iflag=direct`，其他平台无法保证 uncached read 时 fail-closed 并提示使用 fio
- `stream` / `mbw`：可选内存带宽
- `geekbench`：可选 CPU upstream score，不默认跑，不作为 vmbench 总分
- `winsat`：Windows CPU / 内存 / 磁盘（Windows 默认，也可显式选择）

硬件测评（默认硬件选择或体检组合里启用 hardware）会在执行前预检当前 filter 会命中的缺失工具；缺 fio/sysbench 时先自动下载 pin 版静态二进制（Linux，装到用户缓存目录，不改动系统；`--no-tools-fetch` 或 `VMBENCH_NO_TOOLS_FETCH` 可关闭），下载失败或被关闭时回退为提示 Debian/Ubuntu 安装命令与 `vmbench tools fetch` 获取提示。未被 filter 选中的 adapter 不产生误导提示；实际缺失的工具不会触发进程内 fallback 或被静默跳过，而是进入结构化 `error` 字段。官方源码和 release 主包默认不内置第三方二进制工具；`vmbench tools fetch`（fio、sysbench，Linux amd64/arm64）可从本仓库 `tools` release 的独立资产按编译期 SHA-256 pin 下载静态构建并安装到用户缓存目录（`~/.cache/vmbench/binaries/`），不改动系统软件包；自动下载与手动 fetch 均可用 `VMBENCH_TOOLS_URL` 指定镜像（手动时 `--url` 优先）。Linux 本地 fallback 另可从解析后的 vmbench 可执行文件相邻 `binaries/` 或同目录加载，例如 `<exe-dir>/binaries/sysbench_x64`，不会搜索当前工作目录。

## 报告与网络失败语义

- benchmark JSON 使用 schema v2；`run` 报告固定 `scope=hardware`、`extensions=false`，不再输出 `iperf_hosts` 与 catalog provenance 字段；旧版本网络报告中的这些字段仍可被 history 解析。
- 每项结果包含实际 `iterations` 和 `samples_ms`；`bytes_processed` / `ops_processed` 只在 workload 明确报告累计字节/操作数且 sample 语义一致时出现，不从速率、score 或 latency 猜测。
- `run` 没有匹配 workload 或任一 workload 失败时返回退出码 1；非法 regex/iteration/tool 返回参数错误。
- MCP 省略 iterations/timeout 时使用 1 次/5 分钟默认值；显式非法数值、regex 或混入未知项的枚举数组直接以 `isError=true` 拒绝。测量失败仍保留完整 `structuredContent.report` 并标记 `isError=true`。
- Go traceroute 依赖系统 `traceroute` / `tcptraceroute` / `tracepath` / `tracert`；逐目标保留解析地址、是否到达和状态，命令缺失或无有效 hop 会结构化报错，未到目标但有 hops 则为 `partial`。
- IP Quality 只有在元数据、公网 IPv4、DNSBL 和 Port 25 探测均得到确定结论时才生成 0-100 风险 score，不确定时 fail-closed 并保留 error/detail。
- 体检 JSON 使用 schema-v2 envelope，包含 report/app/system/time/config/catalog provenance，并保留旧 v1 字段；Route 包含 `resolved_target/destination_reached/status`，Ping 包含 `connection_state`。体检 HTML 展示硬件 workload、网络身份、完整 route hops、各网络 section 明细和 error。
- CLI 的 `--json` / `--html` / `--markdown` 使用同目录临时文件、fsync、rename 原子导出，Unix mode 为 `0600`。`--save-history [--history-tag TAG]` 可写入原子本地历史（Unix 目录 `0700`、文件 `0600`）；`history add/list/show/delete` 管理本地报告。

## 文档

- [产品说明](product.md)
- [技术栈](tech-stack.md)
- [评分与诊断设计](score-design.md)
- [TUI 设计](tui-design.md)
- [变更记录](CHANGELOG.md)
