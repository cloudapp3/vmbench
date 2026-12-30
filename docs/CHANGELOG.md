# VMBench Changelog

## 未发布

## v0.20.0（2026-12-30）

- 发布构建升级至 Go 1.26.12 和 golang.org/x/net v0.64.0，修复网络请求处理相关安全问题。
- 回程路由升级为离线四档双维判定（`精品线路` / `优化线路` / `普通直连` / `绕路线路`）：补齐 `AS58807 (CMIN2)`、`AS10099 (CUG)`、`AS19174` 与软银/IIJ/国际 Tier-1 最长前缀表，支持跨网借道（如电信借道 9929/CMIN2）、CTG/CUG 直连、软银/IIJ 识别，以及基于本机归属地区 + 海外口岸指纹 + 国内入境下界 RTT 的绕路识别；默认回程目标剔除 `4809/9929/58807` 专网靶点并收敛探测并发。
- 统一中英文测评文案与 README 演示素材，中文 `run --help` 的首行也使用中文。
- OpenSSL 优先使用 EVP 与 16 KiB 块长，每项默认采样 2 秒，兼容旧版 OpenSSL 的参数。
- 网络身份补充探测改为并行。公网 IP 直绑本机网卡时跳过 STUN，其他场景缩短 STUN 探测预算。邻居探测保留简洁的错误信息。
- 回程摘要优先采用已确认的骨干线路，报告可输出 `route.summary`。加入教育网 `CERNET` 和科技网 `CSTNET` 的前缀及 ASN 判定。
- 流媒体探测超时单列为 `timeout`，剩余时间充足时可重试一次。

## v0.19.0（2026-12-08）

- `vmbench run` 默认做九项完整测评并保存本地历史。`run -q` 运行含硬件和流媒体解锁的快速测评。脚本可用 `--only hardware` 固定为硬件测试，用 `--no-history` 关闭保存。
- CLI 简化入口，移除 `list`、`score`、`nodes`、`tools`、`serve-share` 和 `history add`。保留 `score`、`nodecatalog` 等 Go 包、自动工具下载以及独立的 `vmbench-hub`。此前已隐藏客户端报告对比。
- 随测分享增加 VPSHub Bench 实时会话、`--tag` 机型标签、双语报告和长图回执。CLI 输出 NodeSeek Markdown 与 HostLoc BBCode，并支持 OSC 52 复制。
- 论坛 Markdown 在顶部呈现测评摘要，原始分项表默认折叠。
- 交互终端实时刷新测评进度，TUI 增加分栏布局，HTML 和网页报告支持明暗主题。
- 升级到 Go 1.26.11，更新 Brotli 和 Zstandard 压缩依赖以修复安全问题。

## v0.18.0（2026-12-07）

### 客户端入口调整

- CLI、TUI 主菜单与帮助页已隐藏报告对比入口。`checkupcompare` 保留供后续网页端调用。

### 完整测评提速

- 硬件与带宽测速各自独占阶段，回程、延迟等网络诊断并行执行。邮件和 IP 质量共享一次端口探测。
- TCP 无响应时更快回退到 ICMP。核心城市与 China 大包延迟矩阵并行执行，省级 TCP 大包结果继续要求有效的载荷确认。
- sysbench CPU 显式使用 3 秒采样窗口。缩短 sysbench 内存、OpenSSL、CPU steal 和 fio 的默认采样，每个挂载点的 fio 测项共用临时文件并在结束时清理。
- 全球测速并行预探测镜像并复用握手延迟。缩短 Cloudflare 与全球下载采样窗口，吞吐稳定后可提前结束。

### 测评摘要与可视化报告

- CLI 和 Markdown 顶部用实测结果归纳机型、超售迹象、网络、回程和综合表现。终端展示易读单位与硬件档位条，`--verbose` 展开诊断明细。
- 31 省延迟表在宽终端及 Markdown 中并排显示，窄终端改用单列。TUI 测评结果按 `Tab` 或 `Enter` 切换总览与可滚动详情。
- 随测 `--share` 和 TUI 上传优先向 `bench_hub` 提交脱敏 JSON，用于渲染带硬件、带宽、风控和路由的网页报告，并显示省网延迟均值。

### 省级延迟、全球测速与多源 IP 信誉

- `--ping-scope provinces` 输出 China 三网大包延迟矩阵。逐格保留实际协议与载荷。
- `--speed-provider global` 显示海外六区 TCP 握手延迟和下载带宽，同区支持镜像回退。
- 内置 IP 质量报告追加 Scamalytics 欺诈分、多源证据及 ASN / 运营主体用途。
- `full` 与 `proxy` 默认启用省级延迟及全球测速，TUI 配置页支持 `d` 与 `g`。

### 晒单闭环、耗时压缩与生态卡片服务（对标 ECS 全量升级）

- **一步分享与历史快捷读取**：根命令新增 `--share`（跑完直接输出脱敏分享链接）；`vmbench share --last` 与 `vmbench score --last` 直接读取最新本地历史记录；TUI 测评结果页补齐 `m`（导出直贴 Markdown + OSC52 剪贴板）、`s`（保存 JSON/HTML）、`u`（二次确认上传分享）。
- **默认单轮快检与 TUI 快捷控制**：综合测评默认 `iterations=1`（整趟耗时压缩至 ~90s）；TUI 配置页支持 `p` 切换预设、`c` 一键开关 `china_isp` 国内三网测速，并在高级项开放流媒体区域 `media-set`。
- **在线测评卡片（`webviewer/` & `serve-share`）**：内置零依赖 HTTP 晒单服务（`bench.bestcheapvps.org`），服务端强制二次脱敏，卡片页联动 `VPSHub` 与 `IP-VPSMarket` ASN 路由页，`/sh` 托管一键安装脚本；`share` 默认链升级为 `bench_hub,dpaste,0x0,paste_rs`。
- **进程内无特权 TCP/ICMP 路由探测与内置 DoH 自愈**：新增 `internal/netx` 进程级 DoH 自动回退解析器；Linux 优先使用无特权 `IP_TTL` + `IP_RECVERR` 并发路由探测，告别系统 `traceroute` 缺失与 UDP 丢包误报；跨境骨干确认段支持 `backbone-confirmed` 判定。
- **原生/广播 IP 明确判定与一句式速览**：`network_info` 与 `ip_quality` 自动交叉 RDAP/RIR 注册国与定位国输出 `原生 IP / 广播 IP / Anycast`；报告与 Markdown 顶部新增客观事实速览行。
- **纯 Go 硬件双轨兜底、多挂载盘与全架构构建**：新增 `bench/builtin`（`builtin-go`）在 macOS/FreeBSD/386/arm/riscv64 及离线环境自动兜底；`--disk-path auto` 自动枚举多挂载物理盘；新增 `--geekbench-version 4|5|6`；校准评分基线至 `2026-12.1`（移除 `provisional`）；归档移除历史 `vmbench-rs/` 目录。

## v0.17.0（2026-11-17）

### feat(bench): 运行前自动下载缺失的 pin 版 fio/sysbench

- **默认自动下载**：CLI 与 TUI 在 benchmark/checkup 启动前预检当前 filter 会命中的工具；缺 fio/sysbench 时自动从本仓库 `tools` release 下载 pin 版静态构建（SHA-256 编译期校验、fail-closed），装到用户缓存目录 `~/.cache/vmbench/binaries/`——不动系统软件包、无需 root，全新 Linux 主机开箱即得完整报告。CLI 逐工具打印下载/安装/失败明细；TUI 以 toast 披露进度与结果，下载期间停留在配置页（`q`/`Esc` 可取消，重复启动被忽略），结束后续走原启动链。
- **失败回退不阻断**：下载失败（离线、GitHub 不可达、校验失败）自动回退为原行为——受影响 workload 记结构化 `error` 并提示手动安装路径；退出码不受影响。整趟下载 45s 预算，单工具失败继续下一个。
- **开关与镜像**：`--no-tools-fetch`（CLI flag）或 `VMBENCH_NO_TOOLS_FETCH=1`（env，TUI/脚本用）关闭自动下载；`VMBENCH_TOOLS_URL` 指定镜像 base（自动下载与 `vmbench tools fetch` 均生效，手动 `--url` 仍优先）。
- filter 感知：只下载当前 `--filter` 实际会命中的工具；`--only ping,mail` 等不含 hardware 的测评不触发下载。非 Linux 平台保持原提示行为。
- `vmbench tools fetch` 保留为手动/预装路径（`--dest`、`--url` 不变）；uninstall 语义不变（自动下载的二进制同样随缓存根目录清理）。MCP server 暂不自动下载（后续版本考虑）。

### feat(cli): `--preset full` 与测评进度/交互修复（接续 2026-11-18 Antigravity 中断会话的「全部优化」）

- **新增 `full` 预设**：九个 section 全跑，等价 TUI 配置页默认全选——脚本/CI 免 TTY 得到与交互界面一致的完整测评；`--preset` 列表与帮助、MCP capabilities 同步更新。
- **hardware 段逐 workload 子事件**：测评里 hardware section 此前从 section.start 直接到 section.done，sysbench/fio 多分钟无输出；现在逐 workload 发射 `item.start/done/fail`（带指标/错误文本），CLI 进度逐行打印、TUI 事件日志同步展示，与 speed 段逐 provider 子事件对齐。
- **TUI 渲染判定补 stdout**：`stdinIsInteractiveTTY` 改为 stdin **且** stdout 都是终端（`interactiveTTY`）——`vmbench | tee` 这类 stdin 是终端、stdout 是管道的场景不再把转义序列喷进管道，改为给出 CLI 替代命令提示。
- **修复 TUI 配置页 network_info 描述串位**：中英文描述误写成「CPU / 内存 / 内核」，实为网络身份段，更正为「公网 IP · ASN · NAT」/ "public IP · ASN · NAT"。

## v0.16.1（2026-11-03）

### route：回程线路判定修复两处误报（2026-11 sin 实测抓到）

- **分类与逐跳标注统一证据源**：回程线路归类改用与逐跳 ASN 标注相同的内置运营商前缀表，不再走 backtrace 库内部的第二套 ASN 数据库。此前两套库不一致会把 CMI 前缀标成 AS58807，产生 hops 全程 AS58453（普通 CMI）却判「CMIN2 精品（confirmed）」、且 `observed_asns` 与逐跳 ASN 自相矛盾的报告。
- **目的地网络投递效应**：测速节点若本身挂在 CN2 / 9929 / CMIN2 网内，traceroute 末段必然路过对应 ASN。新判定要求精品/优质 ASN 作为**承载段**（其后还跟随其他骨干 ASN 的跳）才确认；仅出现在目的地网络末段的投递跳降级为 mixed（`ct_cn2_mixed` / `cu_9929_mixed` / `cm_cmin2_mixed`，证据串说明「承载未确认」）。真实 CN2GIA / 9929 / CMIN2 全程承载（如 59.43 段后接 202.97 交付跳）仍判 confirmed。
- **CTGNET / CUG 降级为普通线路**：仅见 AS23764 / AS10099 国际交接、无境内 CN2/163 或 9929 证据时判「普通线路」——国际转接不等于精品线路，此前「AS23764 is present」直接判精品属于过度声明。
- 判定逻辑移入 `bench/netio/routeclassify.go`（纯函数，不再依赖 backtrace 的分类入口；bgptools 等其他用途不受影响），配套新增 sin 误报模式与真实精品线路的对照单测。

## v0.16.0（2026-10-28）

一批用户层面体验修复（2026-10 UX 审查产出的全部条目），按主题汇总。

### CLI：退出码与中断语义

- **优雅中断**：CLI 两条执行路径接入 `signal.NotifyContext`（SIGINT/SIGTERM）——中断不再丢掉已完成部分：报告照常写出（含 `--json-out`/`--html`/`--markdown`），打印中断提示并以退出码 `130` 结束。
- **退出码分级**：`0` 全部成功 · `1` 没有产出可用报告 · `2` 用法/参数错误 · `3` 报告已写出但存在失败 workload / section（新增，此前一律 1，"报告写好了但有失败"与"什么都没产出"不再同格）· `130` 中断。设置了 `--json-out` 且部分失败时额外打印 score 提示行。
- **`--json-out`**：新规范拼法（`--json` 旧含义"输出 JSON 报告到文件"迁移过来）；旧拼写 `--json PATH` 仍可用但打印弃用提示，`--json` 与 `--json-out` 同用报错。文档全量改用新拼法。
- **`--timeout` 友好化**：非法时长给出格式说明错误；各子命令 timeout flag help 全部标注作用域（whole fetch / per-node / signature download only 等）。
- **preset/only 冲突**：`--preset` 与 `--only` 同时出现直接报错并解释（此前静默取一边）。
- **help 一致化**：根命令与全部子命令 `--help` 输出到 stdout（parse 错误仍走 stderr）；根 usage 增加 examples 块与无参数行为说明；`vmbench help <topic>` 直接转发对应命令的 `--help`；`vmbench list --json` 机器可读输出；filter/lang flag help 措辞修正（filter 只作用于硬件 workload；`--lang auto` 显式支持）。

### TUI：可用性

- **自动保存历史**：跑完自动写入本地历史（CLI `--save-history` 语义对齐）；用户取消后离开运行页时，补完的部分报告也入历史并 toast「部分结果已保存」。
- **取消确认统一**：运行页 `q` / `Esc` / `Ctrl+C` 一律先弹确认框（`y` 确认 / `n` 继续），三键语义一致。
- **历史页**：`r` 重新加载（失败态保留错误可重试）、`d` 删除记录（`y`/`n` 确认）；列表计数含截断提示。
- **进度可见性**：speed section 逐 provider（china_isp 下逐 carrier）发射 `item.start/done/fail` 子事件——CLI 进度逐项打印，TUI 事件日志同步展示，长 section 不再无输出。
- **全局键**：主题 `t` / 语言 `l` 从 Dashboard 提升为全局键（除文本输入态），注册进 help 注册表。
- **配置页**：全部取消勾选后回车直接 toast「至少选择一个 section」（此前静默无动作）。
- **小屏与窄屏**：低于 `50x16` 提示终端过小；<40 行紧凑视图覆盖 run 与测评两种形态（取消确认内联）；<100 列分组窄列布局。
- **细节**：`s` 保存文件名带时间戳（`vmbench-report-YYYYMMDD-HHMMSS.json`）；toast 移到共享 View 层 footer 上方（不受页面滚动影响）；无 TTY（docker exec / CI / 管道）启动 TUI 直接给出 CLI 替代命令提示，不再喷 raw "could not open a new TTY"。

### share：默认链与回退

- **默认 fallback 链**：省略 `--provider` 时改为 `dpaste,0x0,paste_rs` 链式尝试——dpaste 对数据中心 IP 段返回 403 的场景自动落到下一家。
- **回退规则扩展**：403（封段）/ 429（限流）加入可回退集合（与网络错误、5xx 并列；这些情况下 paste 一定未创建，换家重试安全）；其余 4xx 仍为终态，同一 payload 最多成功上传一次。
- **上传前清单**：脱敏清单（掩掉哪些地址/hostname）在上传前打印到 stderr，而不是只在上传后。
- **失败提示**：全部 provider 失败时提示可用 `--provider 0x0,paste_rs` 换链重试。
- **help 一致化**：`--help` 到 stdout、flag 描述 i18n（en/zh-CN）。

### score：披露与回链

- **置信度以百分比展示**：console 覆盖率/置信度行与维度表统一 `xx%`（此前 `0.85` 小数与覆盖率百分比混排）；表下附一行图例说明公式（覆盖率 × 迭代系数）。JSON 保持 0-1 小数不变。
- **provisional 基线标记**：内嵌基线 JSON 标记 `"provisional": true`（锚点占位待校准），透传到 assessment 的 `baseline.provisional` 字段；console 基线行追加「基线为占位值，尚未校准」。
- **source 回链**：`source` 新增 `version` / `timestamp` / `sha256`（输入摘要前 8 位）三字段——全部取自输入报告本身与输入字节，不引入本地时钟，确定性底线不变（同输入同基线字节级相同输出）。
- **help 一致化**：`--help` 到 stdout、flag 描述 i18n。

### report：console 可读性

- **时间自适应单位**：中位耗时 ≥10s 时以 `xx.xx s` 展示（此前五位数毫秒）。
- **失败汇总行**：表格下输出 `N/M workloads failed`（i18n，en/zh-CN），一眼看到失败规模。
- **窄终端收窄**：console run 表按 `textgrid.StdoutWidth` 探测宽度，窄终端先丢 category 列、再丢 time/latency 列（ping 表已有同款逻辑：先 city/carrier，再 ip/probe）；markdown / 重定向输出不受影响（探测宽度 0 = 全列）。

### 安装与文档

- **Go 工具链基线升级到 `1.26.10`**（安全补丁批次，清掉 govulncheck 门禁新披露的 13 个可达标准库漏洞 GO-2026-6599…6809；唯一保留项仍是已 allowlist 的 GO-2026-4479）。`golang.org/x/term` 随本次直接引用从 indirect 提升为直接依赖。
- **install.sh**：curl 下载显示进度条；GitHub API 限流时提示可设 `GITHUB_TOKEN`/`GH_TOKEN`。
- **文档**：README（中）与 docs/README.en.md（英）同步退出码、`--json-out`、share 默认链、TUI 按键、score 披露；docs/capabilities.md、docs/product.md、docs/tech-stack.md、docs/tui-design.md、docs/score-design.md 对应更新。

## v0.15.0（2026-09-17）

### 展示文案：虚拟化角色 guest 显示为 vm

- `sysinfo.VirtualizationInfo.RoleDisplay()` 只在展示层把 `guest` 映射为 `vm`（`host` 与未知值透传），TUI 系统卡、CLI `sysinfo`、HTML 报告三处统一从原始值改走该方法；JSON 数据字段仍写 `guest`，存量报告读取与新旧兼容不受影响。
- 动机：`kvm (guest)` 里的 "guest" 是虚拟化行话，对非专业用户不直白；`kvm (vm)` 一眼可懂且与 `host` 凑成一对。

### TUI 界面内语言切换 + 默认跟随系统

- **背景**：语言此前只能靠 `--lang`/`VMBENCH_LANG`/手改配置文件，且 TUI 退出时把当次生效语言无条件写回配置（`cfg.Lang = i18n.Lang()`），"跟随系统"被固化成永久钉死——zh 系统用户跑过一次 `--lang en` 后系统语言再变也不跟随。
- **交互**：首页主题行下新增语言行，`l` 键或鼠标点击三态循环：自动（跟随系统）→ English → 中文 → 自动。语言名用自称（English/中文，与界面语言无关），自动态附 `自动 (跟随系统)` / `auto (system)` 后缀；实际显示语言始终取 `i18n.Lang()`。
- **持久化语义**：偏好存 `Model.langExplicit`（""=自动），退出只持久化显式选择——自动态下配置文件 `lang` 字段缺省，下次启动走 `Init` 的 `VMBENCH_LANG` → 系统 locale → 默认链；`--lang` 保持旧行为（当次生效并持久化），存量已钉死的配置尊重不动，用户可按 `l` 切回自动。
- **实现**：i18n 层零改动（`SetLang` 原子换 localizer、`T()` 实时取词零缓存，`menuItems()`/help 均渲染期解析，切语言即刻生效不破版）；新增 `tui/lang.go`（循环环 = `["", ...i18n.Supported()]`，未来加语言自动进环）；`p.Run()` 最终模型取回读 `LangPref()`；新增词条 `tui.dashboard.lang/langCycle/langAuto` + `tui.hint.lang`（双语同步）。
- **测试**：`tui/lang_test.go`（循环顺序、auto 经 `VMBENCH_LANG` 重解析、label 后缀、`l` 键三轮、语言行渲染于主题行正下方）；`mouse_test.go` 补语言行点击测试与 count+1/count+2 几何钉住（theme 行此前无测试覆盖，属补漏）。

### `vmbench share`：跑完即链接的分享子命令（P1a）

- **背景**：对标 NodeQuality 的"结果上传→返回链接"体验，按 [share 设计](share-design.md)（2026-09-11 四项决策定稿）落地 P1a。三条底线不变：显式授权（仅该子命令触发上传，基准/TUI/MCP 零调用，MCP v1 无 share 工具）、不伪造内容（投影忠实、无总分、尾注只陈述实际发生的事）、走已脱敏报告（复用 `redact/` 包）。
- **管道（`share/` 包，stdlib-only）**：`history.Inspect` 分型 run/checkup（含 legacy `suite`）→ `redact.Apply(v, nil)` 复用报告层脱敏（从报告自身收割本机公网地址、幂等）→ share 专属结构化 hostname 掩码（`hostname.redacted`，报告层不掩）→ 投影（`--format text` = markdown 投影 + 尾注，复用 `WriteMarkdown`；`--format json` = 脱敏 JSON 本体，无尾注）→ 512 KiB 体积护栏（`TooLargeError` + 收敛建议，拒绝而非截断）。`Inventory` 只记计数绝不回显原始地址；尾注与 stderr 共用同一 Summary。
- **provider 与 fallback**：`dpaste`（默认）/`0x0`/`paste_rs`/`custom`（需 `--share-endpoint`，仅 https）；`--provider dpaste,0x0` 显式 fallback 链——仅网络错误或 5xx 进入下一家，4xx/解析失败/超限为终止错误，同一 payload 最多成功上传一次；单次 30s 超时、无 provider 内重试、响应体 1 MiB 上限、UA 带 repo 溯源。
- **CLI**：`vmbench share <report.json|->`，flags `--format/--redact/--media/--provider/--share-endpoint/--dry-run/--save-payload/--lang`；`--dry-run` 零网络只打 payload 与脱敏清单；`--save-payload` 0600 原子保存与上传字节完全一致的副本；`--redact none` 沿用既有警告。参数错误（含无法识别的 JSON）exit 2，IO/上传失败 exit 1。
- **checkup markdown 选项变体**：新增 `WriteMarkdownWithOptions(w, report, MarkdownOptions{MediaFull})`，`WriteMarkdown` 委托零值（`--markdown` 行为不变）；`--media full` 切换流媒体为全列表。
- **测试**：`share/prepare_test.go`（分型含 legacy suite、占位符非真实 IP、hostname 掩码、幂等、none 模式、json 投影、超限、MediaFull、尾注与 inventory 一致）；`share/provider_test.go`（httptest 逐家协议形状、5xx/网络错 fallback、4xx 终止、成功即停、响应超限、http:// 拒绝、URL 解析、ParseProviders）；`cmd/vmbench/share_test.go`（exit code 表、dry-run 零网络、stdin `-`、custom+httptest 全流程含 save-payload 0600）。

## v0.14.0（2026-09-11）

### 论坛直贴 markdown 报告（`--markdown FILE`）

- **背景**：对比 NodeQuality 的结论——它的"上传→渲染→截图"链路要到达的终点其实是"一条能直接粘进帖子的内容"，而 vmbench 的分享终点此前只有本地 JSON/HTML。新增 markdown 导出补上这一环，无后端、粘帖即发；定位为 [share 设计](share-design.md) §4 "text 投影"的第一块落地。
- **版式**：一级标题 + 引用行溯源（状态/preset/版本+commit/UTC 时间/耗时/catalog source@revision）；每个 section 一个 `##` 标题，正文为围栏代码块内的 textgrid 等宽表格（CJK 对齐，任意 markdown 渲染器下不乱版式）；run 报告为系统卡 + 硬件表 + 警告列表。
- **media 折叠**：checkup 的流媒体 section 在 markdown 下折叠为总计计数 + 每区域 `available/total` 计数 + 仅异常项（不可看/受限/未知）逐行；console 全列表输出不变。
- **复用与重构**：`report/console.go` 抽出 `writeSystemLines`/`renderWorkloadGrid`，`checkup/console.go` 按同样方式抽出每 section 的 body builder（`writeRouteBody`/`writePingBody`/`writeSpeedBody`/`writeIPQualityBody`/`writeMailBody`/`writeMediaBody`/`writeNetworkInfoBody`/`writeReachabilityBody`），console 输出逐字节不变（既有 console 测试锁定）；markdown writer 与 console 共享这些 builder，未来 `share` text 投影同源。
- **边界**：不嵌 score 评估（share 设计"不出总分"底线）；报告不含 hostname；与 JSON/HTML 同一报告数据源、共享同一份脱敏结果，导出走 `writeFile` 原子写（0600）。
- **测试**：`report/markdown_test.go`（标题/围栏/证据行/缺块省略）；`checkup/markdown_test.go`（fixture 全 section、media 折叠含区域计数与异常项、禁用/失败/空 section 表驱动健壮性、禁用 section 跳过）；`cmd/vmbench/output_test.go`（`--markdown` 双路径接线：run 报告与 checkup 报告落盘、0600）。

### Geekbench 低内存预检 + 临时 swap（Linux）

- **背景**：同为 NodeQuality 借鉴项。geekbench（opt-in 工具）在 <1 GiB RAM 的小机上会失败；NodeQuality 的做法是检测低内存后临时 dd 一个 swapfile 跑完即删。
- **触发**：`catalog.HardwareToolActiveForFilter`（新导出，判定 geekbench 是否真的会跑——含 `--filter` 过滤与空选择=默认集语义）+ `sysinfo.MeminfoTotals`（新导出，Linux `/proc/meminfo` 的 MemTotal/SwapTotal，字节）；阈值 RAM < 1 GiB 且 RAM+swap < 1.5 GiB，swapfile 尺寸补足到 1.5 GiB（64 MiB–2 GiB 夹取）。
- **授权链**：默认只在终端弹 y/n 确认（`confirmUninstall` 泛化为 `confirmPrompt`，uninstall 行为不变）；`--auto-swap` 免确认；非终端（含脚本/--json 场景）只打告警；非 root 只打告警（swapon 需 root）。任何失败都只告警不阻断测评。
- **安全清理**：swapfile 非 tmpfs 位置优先（`statfs` 拒绝 TMPFS_MAGIC——/tmp 常为 tmpfs）、剩余空间含 256 MiB 余量检查；文件名 `.vmbench-swap-<pid>`，`O_EXCL` 创建 0600，**进程内零填充**（swapfile 不能稀疏；比 shell 出 dd 避免 coreutils/busybox 差异）；`mkswap`/`swapon`/`swapoff` 走 `exec`。清理幂等（`sync.Once`）：先 `swapoff` 后删文件，swapoff 失败保留文件并打印手动清理指引（绝不删活跃 swapfile）；swap 生效期拦截 SIGINT/SIGTERM，信号也走同一清理（INT→130 / TERM→143）。macOS/Windows 为同签名 no-op stub（`swap_other.go`）。
- **测试**：`cmd/vmbench/swap_linux_test.go`（阈值表测、非交互/非 root/拒绝确认/tmpfs/空间不足只告警、mkswap→swapon→swapoff 序列、swapoff 失败保文件、setup 失败清理残file）；`sysinfo` MeminfoTotals；`--auto-swap` flag 接线。

## v0.13.6（2026-09-11）

### System Info 展开区多卡改版：虚拟化 / 存储 / 内存 / 运行环境证据

- **背景**：Dashboard 选中 System Info 后的展开区（原 "Details" 卡）只有 Features/Arch/Cache 三行（外加 v0.13.3 的国家/ISP），而 `sysinfo.SystemInfo` 里已采集的虚拟化平台、磁盘清单、内存水位、平台诊断等证据没有展示面；CLI `vmbench sysinfo` 已渲染大部分，TUI 一直没接。
- **数据层**：① 新增 `DMIInfo`（product_name/sys_vendor/board_vendor/board_name），Linux 读 `/sys/class/dmi/id/*`（免 root、静默、过滤 "To Be Filled By O.E.M." 类占位串），其他平台零值；写入报告 `system.dmi`（写新读旧兼容，旧报告无此字段按未知跳过）。② Linux `collectMemoryInfo` best-effort 解析 `dmidecode -t 17` 填 `type/freq_mhz/channels`（需 root；非 root 或工具缺失静默留空，零值=未知，对齐 ping ICMP fallback 先例）；此前该三字段仅 Windows 填充。
- **展示层**：`dashboardSysExpanded` 由单卡改为多张条件渲染证据卡（无证据整卡消失），`≥100` 列两列并排、窄端堆叠。卡片：处理器（特性/微架构/缓存/步进/NUMA）、网络（国家/ISP）、虚拟化（平台+guest/host、DMI 机型/厂商、嵌套虚拟化、balloon/KSM 明细含 KSM 共享页数、风险 `(!)` 标记沿用 OversellSignals 语义）、内存（规格 `DDR4 2666 MT/s ×2`、占用快照）、存储（启动盘+设备/FS/容量/挂载点）、运行环境（uptime/负载/swap）。`formatDuration` 补天/小时分支（原先 30 天 uptime 会渲染成 "43200 分"）。KV 行统一走 `comp.KVGrid`（标签列自动对齐）。
- **CLI**：`vmbench sysinfo` 控制台在 virtual 行后新增 DMI 机型行（`机型 : ProductName (Vendor)`，有值才显示）；memory 行追加 `2666 MT/s ×2` 速度后缀（未知时维持原样）。
- **文档**：`docs/tui-design.md` Dashboard 展开区描述重写；`docs/capabilities.md` sysinfo JSON 示例补 `dmi` 字段。
- **测试**：`sysinfo/dmi_linux_test.go`（识别串采集、占位串过滤、缺目录零值）；`sysinfo/memory_linux_test.go`（dmidecode 解析：双通道 DDR4、半插槽 LPDDR5、空槽 Unknown 不抢占、坏速度/孤儿字段健壮性）；`tui/dashboard_render_test.go`（全证据卡渲染、窄端堆叠、空证据整卡消失）；`cmd/vmbench/main_test.go`（控制台 DMI/内存规格显示与未知省略）。

## v0.13.5（2026-09-10）

### TUI：报告历史页

- **背景**：`--save-history` 保存的本地报告此前只有 CLI（`vmbench history list/show`）和被隐藏的 ComparePicker 两个查看途径，TUI 没有直接的「查看历史」入口。
- **改动**：Dashboard 菜单新增「报告历史」（`tui/history.go`）——列表页展示 time/kind/tag/id（与 picker 同一 `loadHistoryCmd`/`historyListMsg` 加载链路，按当前页面分流，最新在前、上限 50 条，懒加载一次会话内复用）；`↵`/`v` 打开当前记录（run -> Results 页、测评 -> CheckupResults 页，复用 `viewRecordCmd`），`Esc` 逐级返回（报告页 -> History -> Dashboard）；空态提示 `--save-history` 与 `vmbench history add`。原 `reportCameFromPicker` 布尔泛化为 `reportFrom page`，picker 与 history 两个来源共用同一返回语义，原行为不变。
- **帮助/滚动**：`helpFor`/`helpSectionTitle`/`helpPageOrder` 注册新页（footer 与帮助页同源），`focusedContentLine` 接入 `historyFocusedLine` 光标跟随；i18n 新增 `tui.menu.history`、`tui.help.sec.history`、`tui.history.*` 双语 key。
- **compare 临时隐藏**：新增根级 `features.go` 单开关 `FeatureCompare=false`，隐藏 CLI、历史和 TUI 中的入口。底层对齐逻辑和兼容性规则继续保留。
- **测试**：`tui/history_test.go`（列表渲染 en+zh 边界、空态/错误态、enter 打开 run/测评并逐级返回、focused-line 与渲染互锁、dashboard 菜单进入懒加载）；`TestDashboardClickActivatesMenuItem` 改点历史菜单行并取消 skip；`TestCtrlCQuitsFromEveryPage` 经 `helpPageOrder` 自动覆盖新页。

## v0.13.4（2026-09-10）

### 流媒体解锁默认集合收敛为 globe

- **背景**：`media` section 默认跑 `all` 全平台 180+ 家，是所有 section 里耗时最长的一块；多数场景只关心主流跨国平台与 AI 服务。UnlockTests 的 `globe`（Multination，41 家）已包含全部 14 家 AI 平台（ChatGPT/Claude/Gemini/Copilot/DeepSeek 等），`ai` 集合仅用于单独测 AI，`globe,ai` 与 `globe` 等价。
- **改动**：`checkup.DefaultMediaSet()` 由 `all` 改为 `globe`；checkup 归一化空值兜底、`--media-set` flag 默认值（改为直接引用 `DefaultMediaSet()`，不再漂移）、MCP 工具描述、双语 flag 帮助、README/capabilities 默认值列一并收敛。全平台改为显式 `--media-set all`。
- **不变**：显式传入的 media_set（`all` 与任意地区组合）原样透传；报告 `set` 字段与展示面无改动。TUI 配置页仍不暴露 media set 选择（维持"别往这页加配置项"的决策），勾选流媒体即按默认集跑。
- **测试**：`checkup/options_test.go` 新增 `TestDefaultMediaSetResolvesAndFillsMediaSection`——默认集可解析、media section 空值兜底默认集、显式 `all` 优先三条断言。

## v0.13.3（2026-09-10）

### TUI：首页 System 卡片显示公网 IP 与 ASN

- **背景**：公网 IP / ASN 证据此前只在跑完测评后的 network_info 结果卡可见；打开 TUI 第一屏看不到「这台机器是谁」。买 VPS 后第一时间要确认的正是 IP、ASN 与归属，本版本把这份轻量证据搬到启动首页。
- **数据层**：`bench/netio` 新增导出 `ProbePublicIdentityLite(ctx, ipVersion)`——复用 `probeNetworkIdentity` 核心链路（ipify 地址 + ipwho.is ASN/Org/ISP/国家元数据，v4/v6 双栈并行，单请求 8s 超时，元数据不完整 fail-closed），防御性置 nil 跳过测评用的补充探测（STUN NAT、RDAP/BGP 30s、CIDR 邻居、IPv6 子网），首页探测成本从 30s+ 降到两次轻量 HTTP。
- **接线**：照 `loadSysinfo` 模式在 `Init()` 批处理里追加 `loadNetIdentity()`（整体 20s 预算兜底）→ `netIdentityDoneMsg` → Model 存 `netIdentState{loading, v4, v6}`；部分成功即采用（地址拿到、元数据超时 → 只显示 IP）。
- **展示**：System 卡片网卡行后新增 `IPv4` / `IPv6` KV 行，格式与测评结果卡共用同一 `publicIdentityValue`（`IP  AS#### Org`，Org 缺省回退 ISP）；加载中显示 `detecting...` 占位（i18n en/zh-CN），离线静默隐藏整行（offline must not nag，对齐 nodecatalog 先例）。System Info 展开区另显示国家与 ISP。鼠标菜单命中区不受影响（卡片在菜单下方/右侧，不移动菜单行）。
- **脱敏边界**：该行明文显示本机公网 IP——`--redact` 只覆盖保存/分享的报告导出面（JSON/HTML/console/history/MCP），不覆盖本机实时屏幕；与 System 卡片既有 hostname 明文同语义。
- **测试**：`bench/netio/network_identity_test.go`（lite 探测不触碰补充 provider、离线返回空 partial 结果）；`tui/dashboard_render_test.go`（v4/v6 显示含 ISP 回退、加载占位、离线隐藏、展开区国家/ISP）；`tui/app_test.go`（消息落地更新模型与离线分支）。

## v0.13.2（2026-09-10）

### TUI：Ctrl+C 全局退出

- **背景**：Bubble Tea 的 raw mode 清掉终端 `ISIG` 位，^C 不再产生 SIGINT，而是作为普通 `tea.KeyMsg` 进入 `Update`；此前没有任何页面绑定 `ctrl+c`，按键被静默吞掉，只能用 `q` 退出（bubbletea 内置的 SIGINT 处理只覆盖外部 `kill -INT`）。
- **修复**：`tui/app.go` 的 `tea.KeyMsg` 分支最前面加全局 case——任意页面、包括取消确认弹窗内，`Ctrl+C` 先取消运行中的 run/checkup context 再 `tea.Quit`，语义与运行页的 `q` 一致；无运行时 `cancel` 为 nil，安全直退。
- **帮助注册表**：`tui/help.go` 全局条目新增 `Ctrl+C`（复用 `tui.hint.quit`，进帮助页全局区、不进 footer——footer 已有 `q`）；README Keys 行与 `docs/tui-design.md` 全局按键节同步。
- **测试**：`tui/app_test.go`——所有页面（含帮助页）Ctrl+C 产生 Quit 命令并调用 cancel；确认弹窗内绕过 y/n 直接退出；无 cancel 函数时不 panic。

## v0.13.1（2026-09-10）

### sysinfo 硬件证据展示接线

- **背景**：v0.13.0 落库的硬件证据（超售信号、主网卡、缓存层级）只进 JSON，屏幕上看不到。本版本把三组证据接入全部展示面，取值收敛在 `sysinfo/present.go`，无新采集。
- **共享取值**：`OversellSignals()` 增补 `State` 原始证据词并新增 `OversellSignalsText()`（`balloon=present (!) / ksm=disabled` 一行文本，`(!)` 标记买家风险）；`NetworkInfo.PrimaryNIC()` 渲染 `virtio_net (1af4:1000)`；复用 `FormatCacheLine`。
- **五个展示面**：benchmark console 系统头三个条件行（checkup console 经 hardware 段复用自动继承）；benchmark HTML sys-cards 下一行 muted 证据行；checkup HTML 系统信息区（超售/网卡 metric + badge 分级：Risk=warn、Off=ok reassurance，CPU metric small 追加缓存行）；TUI dashboard 系统卡与详情卡；TUI compare 报告卡（两机对比超售差异）。
- **零证据即零渲染**：裸机无 balloon/KSM 证据 → 整行消失（不显示假安心）；无设备 backed 网卡、无缓存证据同样跳过。CPU `stepping` 仅入 JSON 不接显示（裸数字买家无从解读）；内存运行态 used/available 暂不接显示（采集时点语义需专门文案，待后续版本）。
- **测试**：`sysinfo/present_test.go`（State 与 On/Risk 一致性、PrimaryNIC 五形态、缓存排序与分数渲染）、`report/render_test.go`（console/HTML 正反向）、`tui/dashboard_render_test.go`（dashboard/compare 卡正反向）。

## v0.13.0（2026-09-10）

### 报告脱敏：本机公网 IP 默认替换为文档保留段地址

- **背景**：测评报告在多处原样记录本机公网 IP（结构化身份字段、IP quality 自由文本证据、BGP/CIDR 网段、反向 DNSBL 标签、内嵌 hardware Document），而报告会以 JSON/HTML 落盘、写入 history、经 TUI 展示并整体返回给 MCP 客户端——分享即泄露。
- **新包 `redact/`**：泛型 JSON 字节级替换——`Marshal → 三次有序替换 → Unmarshal 回原类型`。Pass A 网段/范围（仅当网段数学上包含某本机 IP 才替换，v4 长度保持 /24 下限、v6 /64 下限）、Pass B 反向 DNSBL 标签（`d.c.b.a.` 带尾点）、Pass C 带边界保护的裸 IP（URL、`::ffff:` 映射、相邻部分前缀均可正确处理）。泄漏面是长尾，字节级对未来新增字段自动覆盖。
- **掩码形态**：IPv4 → `203.0.113.1,2,…`（RFC 5737 TEST-NET-3），IPv6 → `2001:db8::1,2,…`（RFC 3849），同一 IP 在一份报告内映射一致；文档保留段自身不脱敏 ⇒ 幂等。内网 IP、hostname、路由 hop、远端节点 IP 保留（不在本机地址集合内）。
- **双入口收口**：`checkup.Run` 与 `vmbench.RunCore` 各自在产出报告前脱敏一次，天然覆盖 CLI JSON/HTML/console、`--save-history`、TUI 卡片与导出、MCP structuredContent、内嵌 run Document；嵌套 RunCore 传 `none` 由外层统一处理。checkup 侧 fail-closed：脱敏失败时丢弃网络身份与 IP quality 证据并告警，绝不返回明文。
- **开关**：默认脱敏；CLI `--redact none` 逃生舱（stderr 打分享警告）；TUI 与 MCP 恒为脱敏。非法值退出码 2；en/zh-CN 双语 i18n。Go API `Options.Redact` 零值即默认脱敏（fail-safe）。
- **测试**：`redact/redact_test.go` 覆盖映射一致性、三类 pass 形态、边界保护、幂等、往返完整性；`checkup/redact_test.go` 用含全部泄漏面的 fixture 断言脱敏后无明文、指标无损；CLI 校验测试（`--redact bogus` → 2）。

### 测评 route 展示：ECS 式具体线路

- **线路成为第一公民**：route 部分三个输出面（TUI 结果卡 / console / HTML）统一展示回程具体线路（如 `电信CN2GIA [精品线路]`）。取值优先保守分类 `classification.label`（清理对齐空格），分类缺失或 inconclusive 时回退翻译 `observed_asns`（含 AS4809+AS4134→CN2GT、单 AS4809→CN2GIA 消歧，沿用上游 ECS 标签表），两者皆无显示本地化的「未知线路」。
- **色调分级共享**：新增 `checkup.RouteLineText` / `RouteLineTone` 供三个输出面共用——精品/优质线路为成功色、163/4837/CMI 等普通干线为中性色、证据不足为警示色；HTML route 摘要表 badge 按分级着色，逐跳表中命中中国骨干网 ASN 的行加高亮 badge。
- **console 主表收敛**：route 表从 9 列收敛为 `目标/解析IP/线路/置信度/状态` 5 列；未到达以 `partial (unreached)` 并入状态列，probe/hops 等探测出处仍在 HTML 与 JSON 证据中保留。
- **测试修复**：catalog 两个工具预检测试补 `XDG_CACHE_HOME` 隔离（同 v0.11.0 对 `cmd/vmbench` 的修复）——开发机已 fetch 过 pinned fio 时 `resolveTool` 缓存回退会掩盖 missing 证据，导致 `TestMissingHardwareToolsForFilterOnlyChecksMatchingAdapters` 误报。

### Ping：TCP 全静默目标自动 ICMP echo fallback

- **背景**：catalog 中 `*.endpoint.nxtrace.org` 等 traceroute 端点对 TCP SYN 静默丢包（ACL drop 而非 reject），ping 部分长期出现成片 `error no_response`——目标是活的，只是不回 TCP。独立出口复现 + ICMP 反证确认这是目标策略而非路径问题。
- **fallback 语义**：10 次 TCP 探测全部静默（0 open、0 RST）且未取消时，追加一次系统 `ping`（`bench/netio/ping_icmp.go`；Linux `-c/-w`、macOS `-c/-t`/`ping6`、Windows `-n/-w`，沿用 traceroute 的 shell-out 模式，无需 root）。ICMP 有回包则该行改记 `status=ok`、`probe_protocol=icmp-echo`、`probe_tool=system-ping`，延迟/抖动/loss 来自 ICMP 证据，`connection_state` 留空；ping 缺失或 ICMP 也无响应时维持原 TCP error 不受影响。
- **跨 locale 解析**：逐次 RTT 只取带 `ttl=` 标记的回包行中的 `time=10.7 ms` / `时间=338ms` / `time<1ms`，天然跳过 rtt min/avg/max/mdev 与 Windows 往返均值等汇总行（含中文 Windows）。
- **展示**：TUI ping 卡对 icmp-echo 行追加 `icmp` 标记并按警示色（同 refused/mixed）着色——TCP 死、ICMP 活属于降级路径；HTML 报告经既有 `probe … via …` 列自然呈现；compare 逐行沿用 `probe_protocol`，section 级标签更新为 `tcp-connect+icmp-echo`。
- **范围**：RST/refused、mixed、DNS 失败等路径不触发 fallback；`vmbench-rs` 尚未同步（见 `docs/rust-port.md`）。

### Node catalog `auto`：每次自动拉取 + 静默回退（借鉴 ECS 分发模式）

- **背景**：`auto` 此前从不联网，只读本地缓存，而缓存只有手动 `vmbench nodes update` 才会写入——对多数用户 auto 等价于 embedded，节点数据随版本定死。上游（speedtest.cn-CN-ID 等）每日更新，快照却停在发布日。
- **新语义**：`auto` 每次 load 都 best-effort 拉取 manifest（`nodecatalog/remote.go`）：镜像链顺序尝试（raw.githubusercontent → jsDelivr → gh-proxy → spiritlhl CDN），共享 5s 超时、非最后镜像 2s 软帽；每个候选必须通过 HTTPS fetch → strict schema → revision pin 三关。成功即用（source 记为 `remote`）并把原文原子写入缓存作离线兜底。
- **静默回退**：一切拉取失败（DNS/超时/5xx/镜像不可达/schema 无效/pin 不匹配）回退 cache→embedded，不产生任何 warning——离线不该唠叨；仅成功后缓存写失败与 manifest 过期会告警。pin 不匹配的远程 revision 不覆盖已钉住的缓存。
- **信任模型**：与 ECS 融合怪同模式——信任根是 HTTPS（TLS）+ 严格 schema decoder，不涉及签名密钥；镜像链只是分发端点，前缀代理即使被替换内容，影响面也仅限测试目标指向（无代码执行、无凭据泄露）。镜像链为单个 string var（`DefaultManifestURLs`），可用 `-ldflags -X` 整体替换，增删镜像无需发版。需要端到端强保证时仍可用 `nodes update`：显式提供 Ed25519 trust root 与 detached signature，验签通过才原子写入缓存。
- **数据保鲜**：仓库 `nodecatalog/nodes.json` 即 live manifest（raw URL 直接服务仓库文件），维护者用 `scripts/gen_isp_nodes.go` 再生成、审查、bump revision 后直接提交；embedded 快照随 `go:embed` 同一提交更新。无需密钥仪式。
- **测试**：`nodecatalog/remote_test.go` 九个用例覆盖拉取写缓存、断网静默回退（cache/embedded）、schema 无效静默跳过、镜像链降级、pin 保留、过期、写失败、并发安全；`TestMain` 保证测试二进制永不触网。

### sysinfo 硬件证据数据层（additive，展示面后续接线）

- **内存运行态**：`MemoryInfo` 增补 `used_bytes` / `available_bytes` / `used_percent`（Linux/macOS/Windows 采集，`omitempty`）——是 best-effort 运行时状态而非容量，渲染层须把零值当 unknown 而非空。
- **CPU/网卡证据**：`CPUInfo` 增补 `stepping`；`NetworkInfo` 增补 `primary_driver` / `primary_pci`（首个物理网卡的驱动与 PCI ID，如 `virtio_net` / `1af4:1000`，无设备 backed 接口时留空）。
- **展示辅助（`sysinfo/present.go`）**：`PlatformDiagnostics.OversellSignals()` 把已有的 balloon/KSM 证据映射为买家视角超售信号（On=能力开启、Risk=对买家意味着超售暴露，证据未知则省略）；`FormatCacheLine` 以固定 L1d/L1i/L2/L3 顺序渲染缓存行。均为纯函数，本版本仅入库未接显示（v0.13.1 接线）。

## v0.12.0（2026-09-10）

### 派生评估层：`vmbench score`（政策反转）

- **政策反转**：vmbench 此前承诺"不输出总分/等级"（原始指标优先）。本版本在保持原始指标为唯一事实来源的前提下，新增**确定性派生评估层**：`vmbench score <report.json|->` 基于版本化基线生成 assessment（综合 index/rating、五维度明细、web/build/proxy/storage 场景适配、覆盖率披露）。`Evaluate` 是纯函数——同一报告 + 同一基线 ⇒ 字节级相同输出；评分路径无网络、无时钟。
- **覆盖率不撒谎**：期望指标集按报告自身 config（hardware_tools）∩ requires_kind ∩ platform 计算，optional 指标缺失不拉低覆盖率；CPU 维度无数据或性能维度 <2 有数据时综合分置空并给出 warning；部分维度缺失时 reweight 并在 `basis`/`excluded` 显式披露。legacy suite 报告与 checkup 同样可评。
- **基线数据**：内嵌 `score/baselines.json`（schema_version 1，revision `2026-09.1`）：log 曲线归一化吞吐、固定阈值带归一化延迟/丢包，严格单位纪律（MiB/s ≠ MB/s）；`--baseline` 换外部基线、`--baseline-rev` 钉版本（不匹配即失败）。锚点为知情占位值，待真实 VPS 语料校准。设计细节见 `docs/score-design.md`。
- **一票否决**：场景 profile 的 veto 触发时仅封顶评级至 C（不动 index）；fio Q1 延迟与 Q32 IOPS 各有专属否决线。Ping 平均延迟是地理属性，不入综合分，仅用于 proxy 场景否决。

### 数据层（additive，schema v2 兼容）

- **fio 尾延迟**：新增 `latency_p99_ns` 字段（`ResultEntry` / `RunDetail`，omitempty），fio workload 解析 clat percentile p99；报告各展示面（JSON/HTML/console/TUI/compare）在 p99>0 时并列显示。
- **CPU steal 探针**：新增 workload `CPU Steal (/proc/stat)`（Linux-only，无外部工具依赖，默认 5s 采样，`--filter 'Steal'` 可选/排除），fail-closed：计数器不前进、回退或格式变化即报错。
- **MCP 政策串**：capabilities policy 从"不输出总分/等级"改为"派生评估走 `vmbench score` CLI，MCP 本身不评分"。

## v0.11.0（2026-09-09）

### "suite" 全面更名为 "checkup"（BREAKING）

- **报告种类与组合概念更名**：v0.8.0 合并进根命令的组合测评概念由 "suite" 更名为 **checkup**（中文「测评」）。报告种类、TUI 页面（CheckupResults）、事件（`checkup_start` → `checkup_done` 等）、MCP capabilities 键（`checkup_sections` / `checkup_presets`）与全部双语文档同步更名；tagline 的 "benchmark suite" 属工具集含义，改为 "benchmark toolkit"（中文「工具集」），与报告种类无关。
- **`report_kind` 线格式**：测评报告现在写 `"report_kind": "checkup"`；读取侧兼容旧值 `"suite"`——`history add` / `compare` / 历史记录继续接受 v0.10.0 及更早版本的报告，历史记录里的旧 `kind: "suite"` 读取时归一化为 checkup，旧 run 记录不受影响。
- **MCP `vmbench_suite` 弃用别名删除**（兑现 v0.8.0 公告）：`vmbench_run` 是唯一基准工具；旧客户端调用 `vmbench_suite` 会得到 unknown tool 错误。
- **Go API（BREAKING）**：包路径 `suite/` → `checkup/`、`suitecompare/` → `checkupcompare/`，导出符号同步更名（`checkup.Run` / `checkup.Options` / `checkup.CheckupReport` / `history.KindCheckup` / `vmbench.EventCheckupStart` 等），旧 `Suite*` 标识符不再存在。
- **顺带修复**：`install.sh` 安装完成的示例命令仍指向 v0.8.0 已删除的 `vmbench suite` 子命令（执行会以 exit 2 退出），改为根命令用法；`cmd/vmbench` 工具预检测试补上 `XDG_CACHE_HOME` 重定向，开发机已 fetch 过静态工具时测试不再误报。

## v0.10.0（2026-09-09）

### `vmbench uninstall`：二进制自卸载

- **新增 `vmbench uninstall` 子命令**：打印删除计划（历史报告条数、已获取的静态工具、TUI 偏好、数据目录、二进制本体）→ 终端确认 → 按「目录 → 二进制」顺序删除；任一项失败即保留二进制，卸载可安全重跑。`--dry-run` 预览、`--yes` 跳过确认、`--json` 输出结构化计划/结果，en/zh-CN 双语文案。
- **职责边界与 `install.sh` 委托协议配套**：二进制负责文件清理（数据/配置/工具缓存/本体），shell 侧负责 `# vmbench user install` PATH 条目与 systemd/launchd 服务停止；`install.sh --uninstall` 探测到子命令即委托并在委托前停服务，无终端时（如 `curl | bash`）非交互直接执行。自定义 `VMBENCH_HISTORY_DIR` 与 `VMBENCH_CONFIG` 重定向位置一律保留。
- **安全护栏**：系统根目录（`/`、`/etc`、`/usr` 等）与 `$HOME` 拒绝删除；symlink、非目录、非常规文件拒绝；删除前逐项重验（TOCTOU）；dpkg/rpm 管理的二进制警告改用包管理器卸载；手动 service unit 检测提示。`tools fetch` 的静态工具缓存（`~/.cache/vmbench`）纳入清理（shell fallback 此前不清理该目录）。
- **新增顶层 `uninstall` 包**（Plan/Execute/guards，`history.DefaultRoot`、`tui.ConfigPaths` 为配套导出）。

### 文档

- README 移除「自定义目录」`--dir /opt/bin` 示例，对齐 vmflow 安装引导：显式安装只展示 `--system`，`--dir PATH` 保留在 flags 说明中并注明「显式目录不改启动文件，需自行确保在 `PATH`」。`docs/capabilities.md` 同步、`vmbench-rs/install.sh` 示例改用 `/usr/local/bin`；默认目录策略不变（root `/usr/local/bin`，用户 `~/.local/bin`/`~/bin`）。

## v0.9.0（2026-09-09）

### TUI 配置页改为 ECS 式勾选清单（BREAKING）

- 统一"运行评测"配置页重构为垂直勾选清单：首行「开始评测」光标默认停留，进入页面直接回车即跑；9 个测试项一行一项、默认全勾，`空格`/`回车` 勾选、`1-9` 数字键快切，开始行实时显示启用项数与按历史均值估算的总时长。
- **默认行为变化（BREAKING）**：默认全勾意味着 TUI 直接回车产出 suite 全量报告（此前默认"仅硬件" run 报告）；缩小范围取消勾选即可。
- 高级参数（迭代次数 / IP 版本 / 超时 / 节点目录）收进底部可展开的「高级设置」行，`←→` 循环改值；硬件工具、workload 过滤、speed/route/media/IP 来源等细节卡片移除，自动采用与 CLI/MCP 相同的文档化默认值。
- 移除随之失效的 suite 汇总/渲染死代码与旧测试（净约 1000 行）。

### `vmbench tools`：opt-in 静态工具二进制分发

- **新增 `vmbench tools` 子命令**（`status` / `fetch`）：解决"系统没装 fio/sysbench → 磁盘/CPU/内存 workload 全部结构化报错"的开箱体验。`fetch` 从本仓库稳定 `tools` release tag 的独立资产下载 pin 版静态构建（fio 3.39、sysbench 1.0.20，Linux amd64/arm64），流式下载按 `toolbin` 包编译期 SHA-256 pin 校验（信任根 = TLS + 源码 pin，独立于每次 release 的 checksums.txt），不匹配 fail-closed 不落盘；原子安装到用户缓存目录 `~/.cache/vmbench/binaries/`（`--dest` 可覆盖，`--url` 支持镜像），不改动系统软件包。`status` 列出全部硬件工具的解析路径。
- **工具解析顺序扩展**：PATH → 可执行文件相邻 `binaries/`（管理员放置，优先）→ 用户缓存目录（fetch 产物）。政策不变：主 release 包仍不内置第三方二进制、不搜索当前工作目录、缺工具仍进结构化 `error` 不回退进程内算法。
- **预检提示**：CLI 预检在 apt 提示后新增 `vmbench tools fetch ...` 一行提示（en/zh-CN）。
- **构建管道**：`scripts/build-tools.sh`（Alpine musl 静态构建 + 静态断言 + sha256 输出）与 `.github/workflows/tools-release.yml`（手动触发，原生 amd64/arm64 runner 构建，资产覆盖上传到 `tools` tag）。重 pin 需重建资产并同步更新 `toolbin` 哈希。GPLv2 源码提供义务与许可证表见新增 `docs/THIRD-PARTY.md`。
- 顺带修正历史遗留：仓库 `binaries/sysbench_x64` 为 musl 动态链接，在 glibc 系统不可执行；官方静态资产即为替代。

## v0.8.0（2026-09-08）

### run/suite 合并进根命令（BREAKING）

- **跑测评不再需要二级命令**：`run` / `suite` 子命令删除，全部基准 flag（合并后 23 个，名称不变）提升到根级。迁移示例：
  - `vmbench run` → `vmbench`
  - `vmbench run --filter 'SHA|AES' --json r.json` → `vmbench --filter 'SHA|AES' --json r.json`
  - `vmbench suite --preset quick` → `vmbench --preset quick`
  - `vmbench suite --only ping,mail` → `vmbench --only ping,mail`
- **默认只跑 hardware**：非交互调用不带 `--preset` / `--only` / `--skip` 时只跑硬件基准（兼容旧 `vmbench run`）；网络 section 需要 preset 或 `--only` 显式选择。`vmbench --lang zh-CN`（唯一显式 flag 是 `--lang`）打开对应语言的 TUI 而不开跑基准。
- **报告种类规则**（一条规则三处复用，CLI / TUI / MCP 共用）：解析 preset/only/skip 后，生效 section 恰好只有 `hardware` → 走 run 路径（`vmbench.RunCore` → run 报告 / KindRun），否则走 suite 路径（`suite.Run` → suite 报告 / KindSuite）。run 报告与旧 `vmbench run` 字节级兼容，history / compare 可与旧 run 记录配对。**语义变化**：旧 `vmbench suite --only hardware` 产出 KindSuite，新 `vmbench --only hardware` 产出 KindRun——依赖 report kind 的 history / compare 流程需要注意；`--preset` 等多 section 组合不受影响。
- **旧命令入口**：`vmbench run` / `vmbench suite` 现在输出迁移提示（指向根级用法与 `--help`）并以 exit 2 退出，不做 flag 转发。根命令新增拒绝多余位置参数（旧 run/suite 静默忽略）。
- **TUI 统一配置页**：Dashboard 的 run/suite 两个入口合并为一个"运行评测"，进入单一配置页——preset 胶囊首位是"仅硬件"（与 CLI 默认一致）+ Custom + 4 个 suite preset，9 个 section 开关与硬件工具 / workload 过滤 / speed / route / media / IP 来源等细节卡片按开关状态按需展开，焦点自动吸附可见字段；启动时按报告种类规则分流。**顺带修复 bug**：旧硬件配置页启动后从不切换页面，进度视图与取消弹窗实际不可达。
- **TUI 单一运行页**：Suite 运行页并入统一运行页，按 runKind 分流渲染 workload 网格（run）或 section 网格（suite）；取消弹窗按 kind 选文案；结果页保持分开（run 报告与 suite 报告形状不同）。TUI 偏好文件删除死字段 `last_mode` / `last_engine`（旧 config.json 的多余 key 读取时被忽略）。
- **MCP 合并**：`vmbench_run` 暴露完整基准面（preset / only / skip / 硬件工具 / catalog 选项等 17 参数并集），用同一报告种类规则分流；`vmbench_suite` 保留为弃用别名——路由到同一 handler，schema 完全一致，Title 标记 Deprecated，计划 v0.9.0 删除。

### install.sh 对齐 vmflow 安装器（PATH 处理 / --system / --uninstall）

- **PATH 处理**：安装目录自动选择改为复用已有安装（`~/.local/bin`、`~/bin`、`/usr/local/bin`）→ root 用 `/usr/local/bin` → 普通用户优先已在 `PATH` 中的 `~/.local/bin`/`~/bin`；自动装到主目录且该目录不在 `PATH` 时，向 `.zshrc`/`.bashrc`/`.profile` 幂等追加 `# vmbench user install` + `export PATH=...` 块并打印 reload 命令。此前装到不在 PATH 的目录（如 `--dir /opt/bin`）只会打印绝对路径提示，随后必然 `command not found`。显式 `--dir`/`VMBENCH_INSTALL_DIR` 绝不改启动文件，只打印 PATH 警告与精确的 export 提示；`--no-modify-path`/`VMBENCH_NO_MODIFY_PATH` 可整体关闭启动文件修改。
- **`--system`**：系统级安装到 `/usr/local/bin`（或显式 `--dir`）。root 直接安装；非 root 先验证 sudo（`VMBENCH_SUDO` 可指定绝对路径）再下载，sudo 仅用于目标目录检查（test/mkdir 固定绝对路径）与 `/usr/bin/install` 写入。
- **`--uninstall`**：优先委托 `vmbench uninstall` 子命令（向前兼容）；否则 shell 兜底——定位二进制（--dir → PATH → 常见目录）、stop/verify 手动创建的 `vmbench` systemd/launchd unit（stop 失败即 fail-closed，不动任何文件）、删除二进制与平台数据目录（Linux `${XDG_DATA_HOME:-~/.local/share}/vmbench`，macOS `~/Library/Application Support/vmbench`，含本地历史报告）、TUI 偏好配置目录（Linux `${XDG_CONFIG_HOME:-~/.config}/vmbench`，macOS 与数据目录同级；拒绝符号链接/非目录路径），并从启动文件精确移除自己写入的 PATH 块（awk 逐块匹配，用户手写行与其他安装的块保留）。终端交互确认；`curl | bash` 管道下跳过确认。
- **加固**（与 vmflow 同款）：`tar --no-same-owner`（root 解压不恢复归档 uid/gid）；目标路径为符号链接/非普通文件时拒绝覆盖；`--version`/`--dir` 值校验（含 `=` 形式与 env 变量，全部在任何下载动作之前）。
- README / zh-CN README 同步：Quick Start 换成 `--print-install-dir` + `export PATH` 一行式；Install 节重写目录选择与新 flags；新增 Uninstall 节。install_test.go 从 2 个测试扩到 21 个（fake curl / fake uid / fake sudo fixture；PATH、--system、目录复用、参数校验、卸载全覆盖）。

## v0.7.0（2026-09-08）

### CLI 命令面精简（BREAKING）

- **`run` 回归纯硬件基准**：删除 `--scope` / `--iperf-host` / `--node-catalog` / `--node-revision` / `--node-cache`。`vmbench run` 只编排外部工具硬件 workload，网络诊断（route / ping / speed / IP 质量 / mail / media 等）全部由 `vmbench suite` 提供；`suite` 侧对应参数不受影响。迁移：`vmbench run --scope network|all` → `vmbench suite --only ...` 或 `--preset`。
- **删除 `--mode`**（run）：纯 legacy 参数，删除前已归一化为 `single` 并只发兼容 warning。
- **删除 suite 的 9 个 `--no-*` 开关**（`--no-hardware/--no-network-info/--no-route/--no-ping/--no-speed/--no-ip-quality/--no-reachability/--no-mail/--no-media`）：与 `--skip` 语义完全重叠。迁移：`--no X` → `--skip X`。
- **MCP `vmbench_run`** 同步删除 `mode` / `scope` / `iperf_hosts` / `catalog_source` / `catalog_revision` / `catalog_cache_path` 参数（`vmbench_suite` 不变）；参数解码不拒绝未知字段，旧客户端传入已删参数会被忽略并得到默认的硬件基准行为。
- 报告兼容：benchmark JSON schema v2 的 `mode` / `scope` / `iperf_hosts` / `catalog_source` / `catalog_revision` / `node_ids` 字段保留（`compare` / `history` 继续解析旧网络报告并参与可比性警告）；新 `run` 报告固定 `scope="hardware"`、`extensions=false`，不再输出 `mode` 与网络 provenance 字段。
- flag 计数：`suite` 33 → 24，`run` 17 → 12；README/Common Flags 表与 docs 全量同步。

### 自升级命令

- **`vmbench update`**：从 GitHub Releases 自升级——查询最新 release、与当前版本比较、下载对应 OS/arch 归档、按 release `checksums.txt` 做 SHA-256 校验、解出二进制后以临时文件 + rename 原地替换（Windows 先移 `.old`）。`--check` 仅检查，`--version TAG` 固定/降级版本，`--json` 输出结构化状态，`--dest` 指定目标路径；`GITHUB_TOKEN`/`GH_TOKEN` 作为 API bearer token。校验模型与 `install.sh` 一致（checksums over TLS）。新增 `selfupdate/` 包（纯标准库）与 en/zh-CN 成对 i18n；README 与 docs 同步更新。

## v0.6.0（2026-09-07）

### TUI 人性化重构（滚动 / 帮助 / 鼠标 / 配置页 / 对比重做 / 详情页）

- **全页滚动**（`tui/scroll.go`）：中央裁剪实现，每页内容按 offset 切片，`PgUp/PgDn`、`Home/End`、鼠标滚轮统一驱动；页面切换与 resize 自动归零；每行做 ANSI 感知宽度守卫（`i18n.TruncateStyled`），80 列终端长行不再软折行撑破视口。footer 在内容可滚时显示 `n/m` 位置提示，光标移动后最小滚动保持焦点行可见。此前 Suite 结果 9 张卡片在 24 行终端下溢出屏幕且无法查看。
- **帮助页与提示单一事实源**（`tui/help.go`）：`?` 打开当前页优先的按键参考页；footer 提示与帮助页共用 `helpFor()` 注册表；文本输入聚焦（SuiteConfig Advanced / RunConfig Custom 过滤 / Picker 手输）时抑制 `?`/`q` 全局键，避免按键被吞进输入框或误退出。删除死代码 `tui/keys.go`、`tui/styles.go` 与 results.go 中不可达的保存提示分支。
- **鼠标**（`tui/mouse.go`）：滚轮全页滚动；Dashboard 菜单行点击 = 选中 + 确认，主题行点击切换主题。此前启用了 cell-motion 模式却零处理，滚轮事件被吞。
- **RunConfig 新页**（`tui/run_config.go`）：硬件跑分先配置再运行——iterations（1-9）、硬件工具多选、过滤 chips（All/CPU/Disk/Memory/Custom 正则手输），实时 "N workloads planned" 计数与异步缺失工具预检（warning 非阻塞，对齐 CLI）。修复幽灵行 bug：Running 页预填的 workload 列表与 runner 实际执行集合同源（工具×过滤镜像），不再出现永远 waiting 的行；此前硬编码 `iterations=3` 且不过滤。
- **SuiteConfig 摘要卡**（`tui/suite_summary.go`）：启用 section 数、节点目录规模、计划 workload 数、预计总时长（优先近 10 条历史记录的 per-section 墙钟均值，无历史回退静态粗估，hardware 随 iterations 缩放）；统计经 `catalogStatsMsg`/`historyStatsMsg` 异步加载，View 无 IO。新增 `1-9` 数字键快切 section（Advanced 输入态忽略）。
- **Running 反馈**：ETA（首个 workload 完成后按墙钟均值外推剩余，不再误用 MedianTime）、run 级采样计数（消费此前被丢弃的 `EventSuiteProgress` 事件）、当前 workload 迭代迷你条 `▰▱ n/m` 与已耗时；Suite 页 section 行同样显示已耗时。
- **Compare 重做**（`tui/compare_picker.go`）：入口先进历史选择器（最新在前、重验证、上限 50 条），`spc` 标记 A/B（第三条顶掉最旧）、`c` 对比、`v` 查看单条（run→Results、suite→SuiteResults，Esc 返回）、`m` 手输路径模式。kind 路由：两条 run → 既有 delta 表；两条 suite → 在 TUI 内直接渲染 `suitecompare` textgrid（此前必须退出到 CLI）；混合 kind toast 拒绝。Compare 页 View 不再每帧同步读盘（IO 全部移入 Cmd→Msg），flag 双路径仍直达对比页。
- **ResultDetail 新页**（`tui/result_detail.go`）：Results flat 视图 `d` 进入单 workload 证据页——指标 KVGrid、结构化错误红卡、每次迭代采样、适配器原始输出（逐行截宽保换行，超长截断 40 行）；Esc 返回且光标保留。另修复 flat 视图光标无法移动的映射错误。
- 配套：i18n 新增约 90 组 key（en/zh-CN 成对，parity 测试强制）；渲染边界测试扩展到全部新页面（80x24 双语）；`charmbracelet/x/ansi` 转直接依赖；Suite Results 文案补齐 i18n；`docs/tui-design.md`/`README`/`docs/product.md` 同步更新。

## v0.5.0（2026-09-06）

### 多语言界面（en / zh-CN）

- 新增 `i18n` 包（[go-i18n v2](https://github.com/nicksnyder/go-i18n) + 内嵌 TOML 目录），语言目录自动发现：新增语言 = 在 `i18n/messages/` 下新增同名目录。语言选择优先级 `--lang` flag > `VMBENCH_LANG` 环境变量 > `~/.config/vmbench/config.json` 的 `lang` 字段 > 系统 locale（`LC_ALL`/`LC_MESSAGES`/`LANG`，`zh*` 自动归一到 `zh-CN`）> 英文；未知取值回退英文并提示一次。所有子命令（run/suite/tui/list/nodes/sysinfo/compare/history）支持 `--lang`。
- 覆盖面：CLI 用法/参数帮助/校验错误/进度/预检提示、`sysinfo` 控制台标签、TUI 全部页面（菜单、按键提示、弹窗、表格、Suite 配置）、console 与 HTML 报告标签（含 `<html lang>`）。测试守卫：en/zh-CN 目录 key 集双向一致、双 locale 的 TUI 80x24 渲染边界。
- 数据层不翻译：JSON 字段名、状态枚举 token（ok/fail/partial/...）、suite section ID、workload 名称（与 `--filter` 正则匹配耦合）、适配器错误信息与 suite section 计算消息保持英文，翻译只发生在渲染层。
- CJK 宽度修复：TUI 截断改为按显示宽度（此前 6 个中文字符可穿透 10 列上限）；CLI 进度/表格填充改用 cell 对齐的 `PadCells`；tabwriter（按 rune 计数）在报告表格中替换为 `textgrid`（显示宽度对齐）。
- 已知限制（一期）：TUI 语言在启动时固定（无运行时切换键）；MCP 工具描述保持英文；`NormalizeOptions` 等数据面错误保持英文。

## v0.4.1（2026-09-05）

### 修复

- 测速下载请求补齐浏览器 User-Agent（复用 reachability 探测同一常量），部分按 UA 拦截裸客户端的 speedtest 节点不再整体失败；HTTP 200 但响应体为空时输出结构化错误 `endpoint returned no data`，不再产出 0 MiB/s 的假吞吐结果进入 compare。
- `cidr_neighbors`：宣告 CIDR 与本地 /24 完全相同时跳过第二次 bgp.tools 查询（此前同数据请求两次，且 HTML 报告会把同一条目按 subnet/announced 渲染两遍）；console/HTML 既有去重显示与 `ok/partial/error` 状态判定不变。
- 修复 1 vCPU 主机上 sysbench 多核 workload 被命名为 "CPU Single-Core (sysbench)"、导致同一次 run 出现重复 workload 名（结果按名索引互相覆盖）的问题；单/多核命名改为显式标记，不再按 `threads==1` 推断。

## v0.4.0（2026-09-05）

### 第三批：TUI 配置补齐 + IPv6 子网 / CIDR 活跃邻居

- TUI SuiteConfig 新增 `Media Sets`（默认 `all`，与地区互斥切换）与 `IP Quality Sources`（默认 `builtin`，`securitycheck` opt-in）两个多选字段；`china_isp` / `speedtest_isp` 三网 provider 已随动态 provider 列表可选。字段进入宽/紧凑两种布局并通过 80x24 约束，CLI/TUI/MCP 的 Suite 配置契约保持一致。
- `network_info` 新增 `ipv6_subnet`：通过 basics（Apache-2.0）的 RA / ip 命令 / 配置文件三级 fallback 探测本机公网 IPv6 的 on-link 前缀长度（实测 /112），只报原始值不做分配建议。
- `network_info` 新增 `cidr_neighbors`：按 ecs 同源方法（basics baseinfo 解析 bgp.tools 前缀 PNG 像素比例）估算本机 /24 子网与宣告 CIDR 的活跃邻居数/总数；bgp.tools 对部分网络返回 403 或非 PNG 响应时结构化降级为 error 证据。
- 新增直接依赖 `oneclickvirt/basics`（Apache-2.0，仅 `network/baseinfo` 与 `network/ipv6` 子包）。

### 对齐 ecs 的第二批能力（NAT 类型 / BGP 归属 / 逐跳 ASN / 平台诊断）

- `network_info` 新增 STUN NAT 类型完整检测：接入 Apache-2.0 的 [gostun](https://github.com/oneclickvirt/gostun)，输出 Full Cone / Restricted Cone / Port Restricted Cone / Symmetric 分类、mapping/filtering 行为、端口保持与 hairpin 回连能力、逐服务器证据（`stun_nat` 字段）；UDP 受限环境记录结构化错误，原有保守 NAT 启发式证据保留。
- `network_info` 新增 IP 的 BGP/RDAP 归属视图（`ip_bgp` 字段）：通过 backtrace/bgptools 输出宣告 ASN、注册网段/范围、RIR/注册日期/geofeed，以及上游/对等/IXP 关系（RIPEstat + PeeringDB），Tier 1 上游以公开 transit-free 名单标注数量；查询失败结构化降级。
- `route` 结果逐跳新增 `asn` 标注：IPv4 按运营商骨干网段精确匹配（含 223.118.32.0/21 CMIN2 特例），IPv6 使用内嵌的 AS prefix 快照（数据来自 oneclickvirt/backtrace v0.0.21，Apache-2.0，见 `bench/netio/asnprefixes/README.md`）；HTML hop 表新增 ASN 列。
- `sysinfo` 新增 Platform Diagnostics（自研 /proc+/sys 读取，无新依赖）：uptime、load 1/5/15、时区（/etc/localtime）、swap 用量、virtio 气球驱动、KSM（含 pages_shared）、TCP 拥塞控制/队列规则与 rmem/wmem 三元组、嵌套虚拟化 CPU flags（vmx/svm/masked）、HugePages、启动盘；Linux 实测、其他平台留空不报错，`vmbench sysinfo` 控制台与 Suite JSON 的 `system.platform` 同步输出。

## v0.3.0（2026-09-04）

### 对齐 ecs 的四大能力（流媒体 / IP 质量 / 回程线路 / 三网测速）

- 流媒体解锁切换到 Apache-2.0 的 [UnlockTests](https://github.com/oneclickvirt/UnlockTests) 库：`media` section 默认全平台 200+ 服务（原先内置 6 项手写探测已删除），新增 `--media-set`（`all|globe|tw|hk|jp|kr|na|sa|eu|afr|sea|oce|ai` 或逗号组合）与 suite/MCP 的 `media_set` 字段。结果新增 `raw_status` / `unlock_type` / `ip_version`，`Restricted` 计入 available 并在 summary 单列 `restricted`；全量双栈默认约 2-4 分钟。TUI 媒体卡修复此前 `yes/ok/unlock` 判定失效的问题并限制渲染行数。
- `route` section 新增回程线路类型判定：接入 Apache-2.0 的 [backtrace](https://github.com/oneclickvirt/backtrace) 库，基于已采集的系统 traceroute hop 证据（注入缓存 TraceFunc，无需 raw socket / root）输出每目标 `classification{code,label,confidence,rank,evidence}`（163 / 9929 / 4837 / CN2GIA / CN2GT / CTGNET / CMIN2 / CMI）与 `observed_asns`。分类失败只降级不失败 section，compare 仅作证据不参与 delta。
- `ip_quality` 扩展数据源：新增 ipapi.is 归属交叉验证（company/ASN 与 ip-api 不一致时记入 evidence；2026-09 起该 API 匿名档不再提供风险字段，故仅作归属证据、不影响 0-100 评分），结果新增 `sources[]` 状态表；新增 opt-in 外部源 `securitycheck`（`--ip-quality-source builtin,securitycheck`），复用 oneclickvirt/securityCheck 闭源二进制（PATH 或可执行文件旁 `binaries/`），输出 18 库视角的结构化字段与原文证据，二进制缺失时记录 `unavailable` 不影响 section 成败。
- 三网测速：新增 `china_isp` provider（node catalog 新 kind `isp_download`，12 个 speedtest.cn 直连节点按运营商分组顺序下载，50 MiB/节点预算，同运营商节点 fallback；节点数据来自 MIT 的 speedtest.cn-CN-ID，可用 `go run scripts/gen_isp_nodes.go` 刷新）与 `speedtest_isp` provider（Ookla `speedtest` CLI `-s` 按运营商 server ID 分组，ID 来自 MIT 的 speedtest.net-CN-ID）。embedded catalog revision 升至 `2026-09-04.1`。
- 新增 Go 依赖：`oneclickvirt/UnlockTests`、`oneclickvirt/backtrace`（Apache-2.0，与 MIT 兼容）；未复制任何 GPL（oneclickvirt/ecs 编排层）或无许可（securityCheck）代码。

## v0.2.0（2026-09-04）

### Go v0.2 可比较 VPS 证据

- 删除未被任何入口引用的 legacy 进程内 workload 包 `bench/integer|float|memory|diskio` 及仅被其使用的 `bench/common` GC/随机源/sink 工具，只保留仍被 runner 使用的统计函数；硬件测量继续完全依赖外部工具。
- 网络响应读取统一加上限：ip-api.com（4 KiB）、ipify（256 B）、流媒体探测（2 MiB）改用 `io.LimitReader`，防止恶意或异常端点无上限响应体耗尽内存；流媒体探测的读取错误不再被吞掉。
- `sh/build.sh` 与文档中的硬编码 `/root/temp` 输出路径改为 `${VMBENCH_OUTPUT_DIR:-${TMPDIR:-/tmp}}`，其余构建示例直接输出到仓库根目录（已被 .gitignore 覆盖）。
- CI 新增 `cross-build` 矩阵：与 GoReleaser 发布目标一致的 linux/darwin amd64+arm64、windows amd64 五个平台各执行 CGO 禁用的 `go build` + `go vet`，GoReleaser snapshot 现依赖该矩阵通过。

- 移除容易过时的 `vmbench ecs-diff` / `ecs-compare` 静态差异快照命令及其独立对标文档；实际能力以当前 CLI、结构化报告和产品文档为准。
- 修正 TCP Ping 对拒绝连接的误判：TCP RST/refused 现在作为目标响应计入 RTT/received，不再误算 100% 丢包；逐目标新增 `connection_state=open|refused|mixed|no_response`。
- Mail 端口改为顺序探测，避免对共享探测目标的并发突发导致随机假阴性；Suite 与 IP Quality 统一输出 `open|refused|timeout|error`，DNS 超时保持为探测错误，Compare 只使用 `open` 连接延迟。Route 新增 `resolved_target`、`destination_reached` 和 `status=ok|partial|error`，有 hop 但未到目标不再显示为成功；Compare 只接受显式到达目标的 Route 指标，旧报告缺少到达证据时不计算 delta。
- TUI Running 保留 `partial` 独立状态并按严格 Suite 规则计入非成功数量；IP Quality fail-closed 时结果卡继续显示 section error、风险摘要与 Port 25 证据。
- `run` 和启用 hardware 的 `suite` 新增外部工具预检提示；预检复用 workload Name/Category filter，只检查本次实际可能运行的 adapter，Linux 同时输出已知 Debian/Ubuntu 安装命令。Suite CLI 默认在 stderr 实时输出 section 生命周期，新增 `--quiet` 抑制进度。
- CLI JSON/HTML 改为同目录临时文件、fsync、rename 原子写入，Unix mode 收紧为 `0600`。Linux dd read 使用 `iflag=direct` 避免页缓存虚高，其他平台无法保证 uncached read 时 fail-closed；`sh/build.sh` 设置 `CGO_ENABLED=0`，与 GoReleaser 构建保持一致。
- 新增版本化 `nodecatalog/`：Manifest 记录 schema/revision/生成与过期时间；节点记录稳定 ID、地区/城市、运营商、ASN、IP family、protocol、endpoint、source 和流量预算，download 的 `traffic_bytes` 实际限制响应体读取量。默认 embedded 离线快照，并支持 `embedded` / `auto` / 显式 path 与精确 revision pin。
- 新增 `vmbench nodes list|verify|update|health`。远程更新必须由调用方提供 Ed25519 trust root 和 detached signature；验证精确 manifest 字节及严格 schema 后才原子替换缓存（Unix mode `0600`），篡改或 revision 不匹配时 fail-closed。
- embedded route/ping 节点扩展到成都、CERNET、CSTNET 与 IPv6；报告保留实际 catalog source/revision、节点 identity、`probe_protocol` 和 `probe_tool`，IPv6 route 按 family 选址，节点及探测方式变化可追踪。成功 Ping 的零值 latency/jitter/loss 也显式保留。
- sysinfo 新增本机 virtualization system/role；Suite 新增 `network_info`，输出公网 IPv4/IPv6、ASN/provider/location 和保守的 `direct/translated/unknown` NAT 证据。hardware-only `run` 不因此增加公网请求。
- Suite 新增 `reachability`，对 website HTTPS 与 Telegram DC TCP 目标逐项记录 protocol、endpoint、latency、HTTP status、status 和 error。
- Suite JSON 升级为 schema-v2 envelope：加入 `report_kind`、唯一 `report_id`、app build、system、UTC timestamps/duration、规范化 config 和 catalog provenance；保留 v1 version/Unix time 字段兼容旧 consumer。
- Suite HTML 补齐 hardware workload、network info、完整 route hops、ping、provider-level speed、IP quality、reachability、mail/media 及 warning/error 明细，network-only/disabled/failed section 保持 nil-safe。
- 当时的报告对比支持自动识别 benchmark/Suite JSON，并支持两份以上报告。Suite Compare 只有 unit、实际 protocol/IP family、provider/probe tool、target/node identity 和所需 catalog revision 兼容时才计算 delta；HTTP status 等分类码不参与百分比 delta；不兼容时保留值并输出 incompatibility reason。
- 新增原子本地 `history`，支持新增、查询和删除记录；Unix 使用目录 `0700` / 文件 `0600`，`run` / `suite --save-history [--history-tag TAG]` 可直接保存报告，最近 N 份必须为同一 report kind 才比较。
- CLI、TUI、MCP 使用同一 Suite 配置校验/归一化契约，各入口按场景暴露字段子集；TUI 覆盖 iterations、timeout、sections、IP version、hardware tools、speed providers、iperf hosts、route selection、`catalog_source` 和 `catalog_revision`。
- Go TUI 修复 80 列横向溢出，并在低于 40 行时为 SuiteConfig/Running/Results 使用当前字段或逐 section 单行摘要；九 section 与日志/取消提示的最坏组合可在 `80x24` 内渲染。
- 继续只输出原始 time/throughput/latency/detail/error；未重新引入 benchmark 总分、等级或 category score。IP Quality 的 0-100 风险评分仍仅是业务诊断。

### Go 主线测量可信度与安全默认值

- Go 工具链基线升级到 `1.26.6`，CI 与正式 Release 在测试、vet 后运行 `govulncheck`，阻止带可达标准库漏洞的构建发布。
- Runner 改为始终串行、隔离执行 workload，不再并发不同 benchmark，也不再修改进程级 `GOMAXPROCS`、GC 或 OS 线程绑定状态。
- `vmbench run` 默认范围改为 `hardware`；新增 `--scope hardware|network|all`，只有显式启用 network/all 才注册网络 workload，并提示基础网络测试可能传输约 1.75 GB 数据。
- 所有 `bench/netio` workload 最多执行一次真实探测；报告记录实际 `iterations=1`，硬件 workload 继续按请求的 1-9 次迭代聚合。
- 删除 `mode=all` 的第二轮重复 pass；旧的 `--mode multi/all` 仅为 CLI 兼容保留，输出 warning 并只运行一次标准外部工具 catalog。
- CLI 严格拒绝非法 regex、mode、scope、iteration、section、provider 和 tool；`run` 没有匹配 workload 或任一 workload 失败时返回退出码 1。
- Go API 遇到非法 filter regex 时使用永不匹配表达式，不再回退为全量执行。
- Runner 新增逐 workload 的 start/done 回调：首个 sample 前立即发射 `suite_start`，该 workload 返回后立即发射 `suite_done` / `suite_fail`，不再等整批结束；同名 workload 也不会合并事件。

### Go 报告与 Suite 状态

- benchmark JSON 升级到 schema v2，根节点新增 `schema_version`；config 新增 `scope` / `iperf_hosts`，hardware scope 写入 `extensions=false`，network/all 写入 `true`。未实际启用 network/speed 时会清除未使用的 iperf host，避免污染 provenance。
- 每项结果新增实际 `iterations` 与 `samples_ms`；`bytes_processed` / `ops_processed` 改为显式可选累计量，只有 workload 声明 bytes/operations 且成功 sample 语义一致时才输出，不再把 rate/score/latency 猜成 processed。
- Compare 忽略带 error 的 metric，将 `ms avg` 按越低越好处理，不再跨不兼容 throughput 单位计算 delta，并对迭代次数、mode、scope、工具/iperf host 选择与重复 workload 输出可比性警告。
- Suite 成功判定收紧为所有 enabled section 必须 `status=ok`；空状态、`skipped`、`partial`、`error` 均使 `HasFailures()` / finalize 失败并发 `section.fail`，只有 disabled section 发 `section.skip`。
- route/ping/speed/ip_quality/mail/media 各自派生默认 5 分钟的 section timeout context，deadline/cancel 覆盖为结构化 error；hardware 继续按 workload 应用 timeout，不额外套 section deadline。
- Net Ping 全部目标失败时返回聚合 error 但保留逐目标 results；部分成功继续保留全部明细。iperf3 provider 缺少可用 host 时直接返回 error。
- Suite speed provider 默认值收敛为仅 Cloudflare；多 provider 顶层汇总标记 `aggregation=best_per_metric`，避免误解为单一节点的一次测量。
- Suite HTML 对禁用或失败的 speed/IP quality/media section 做 nil-safe 渲染；Go TUI 的 SuiteConfig 初始 Quick preset 现在实际启用 Quick sections，并移除误导性的独立 Multi-Core 入口。

### Go 外部工具与网络可靠性

- 平台默认硬件工具改为：Linux `sysbench,openssl,fio`，macOS `openssl`，Windows `winsat`；其他 adapter 仍可显式选择。
- 本地 Linux fallback 只从解析后的 vmbench 可执行文件相邻 `binaries/` 或可执行文件同目录加载，不再信任当前工作目录下的同名文件。
- sysbench/fio/OpenSSL/WinSAT 在解析不到主指标时 fail-closed；fio 使用唯一临时文件、`--unlink=1`、defer 清理，并按 Linux/macOS/Windows 选择对应 AIO engine。
- Go traceroute 改为系统 `traceroute` / `tcptraceroute` / `tracepath` / `tracert`，最多 4 路并发；命令缺失、无有效 hop、全超时或全部目标失败均结构化报错。
- IP Quality 改为 fail-closed：元数据、公网 IPv4、DNSBL 或 Port 25 结论不完整时不生成 0-100 score；DNSBL zone 改为并发查询。
- Cloudflare upload 改为流式零数据请求体，不再为 50 MiB payload 分配等量内存；Suite 的 Cloudflare 速率换算修正为十进制 Mbps。
- Linux CPU `base_frequency` 修正 kHz 到 MHz 的换算；sysinfo 外部命令统一增加 30 秒超时。
- `sysinfo.Collect(ctx)` 现在把调用方 context 传给所有平台 collector；已取消 context 立即返回 warning，外部命令可被调用方 deadline 提前终止。

### 硬件测评细化

- Linux 默认集中的 `sysbench` 内存 workload 拆分为 read bandwidth、write bandwidth 与 random read latency，继续只输出原始吞吐/延迟/detail/error。
- Linux 默认集中的 `fio` 磁盘 workload 拆分为 4K random read/write Q1/Q32 与 1M sequential read/write Q1/Q8，分别输出 IOPS、MiB/s 与可解析的平均延迟。
- Runner 在每次 iteration 后采集外部工具解析出的吞吐和延迟，并对样本取中位数，避免多次迭代时只使用最后一次外部工具解析值。

### 文档梳理

- 新增 `docs/current-state.md` 作为最新技术与产品状态的总览入口。
- `docs/README.zh-CN.md`、`docs/product.md`、`docs/tech-stack.md` 增加最新状态导览与交叉链接。

### Benchmark runner 修正（早期阶段，当前行为以上述 Go 主线条目为准）

- 此前曾将 `vmbench run --mode all` 修正为先执行 single pass、再执行 multi pass；当前开发版本已进一步删除第二轮 pass，仅保留兼容 warning 与一次标准 catalog 执行。
- 此前并行 workload 的 progress event 曾改为 runner 内串行发射以避免回调竞争；当前开发版本已进一步将 workload 调度整体改为串行隔离。
- 网络探测类 workload 跳过合成 warm-up，避免 ping/iperf 等真实网络探测被重复执行；`Net Ping` 缓存命中时保留真实 elapsed/processed。
- Cloudflare upload / multi-download 增加 HTTP 状态码与 body copy 错误检查。
- 进程内顺序磁盘 workload 不再吞掉非 EOF 读错误，并校验读取字节数。

### MCP Server

- 新增 `vmbench mcp serve --transport stdio`，通过 Model Context Protocol 暴露给大模型客户端调用。
- 首批 tools：`vmbench_capabilities`、`vmbench_sysinfo`、`vmbench_run`、`vmbench_suite`。
- MCP 默认安全策略：`run` 默认 hardware scope、`suite` 默认只跑 hardware、`iterations` 默认 1 且最大 9、`timeout_ms` 最大 15 分钟。
- MCP 输入限制在内置枚举，不接受任意 shell 命令；stdout 只输出 JSON-RPC，诊断写 stderr。
- MCP 返回原始指标和结构化诊断，不引入 benchmark 总分、等级或 category score。
- MCP 现在严格拒绝非法 regex、显式非正/越界的 iterations 与 timeout，以及混入未知项的 section/provider/tool/route preset 数组，不再静默规范化后继续运行。
- MCP 测量失败时保留完整 `structuredContent.report` 并设置 `isError=true`；参数校验失败则返回错误文本且不启动测量。


### GitHub 发布准备

- 修正 `.gitignore`：提交 docs / sh / install 脚本，忽略 `dist/`、本地构建产物和可选第三方 `binaries/`。
- README 增加 CI / Go Reference / MIT badge、中文说明入口、GitHub Releases 安装方式和贡献入口。
- 新增 `CONTRIBUTING.md`、`install.sh`、`docs/README.zh-CN.md`。
- GoReleaser 发布包增加中文 README 与 CHANGELOG，package 描述调整为 VPS benchmark suite。
- 第三方 benchmark 二进制不进入官方源码和 release 包；如需 Linux 本地 fallback，只能放在解析后的 vmbench 可执行文件相邻 `binaries/` 或同目录，当前工作目录不会被搜索。

### 硬件跑分外部工具化

- 新增 `--hardware-tool sysbench,openssl,fio,dd,stream,mbw,geekbench,winsat`，可用 `all` 启用全部 adapter。
- hardware section 默认注册外部工具 workload；当前默认值按平台选择：Linux `sysbench,openssl,fio`，macOS `openssl`，Windows `winsat`。
- `vmbench suite` 的 hardware 不再使用进程内 CPU/内存/磁盘 benchmark，也不在工具缺失时 fallback。
- 新增 `sysbench memory` 外部内存带宽 workload。
- 新增 `dd` 磁盘顺序写/读 workload。
- 新增 `STREAM` / `mbw` 内存带宽 workload。
- 新增可选 `Geekbench` CPU upstream score workload，不默认跑，不作为 vmbench 总分。
- 新增可选 `WinSAT` CPU / memory / disk workload。
- 外部命令 workload 跳过 runner 的 warm-up 二次执行，避免同一外部工具被额外跑一遍。
- TUI Dashboard 移除 Native / Full 硬件跑分入口，保留 External 与 Suite 入口。

### TUI 重新设计

- 新 8 主题系统(`tui/theme/`):dracula / tokyonight / catppuccin / nord / gruvbox / rose-pine / solarized / monochrome,基于 `lipgloss.AdaptiveColor` 自动深浅适配
- 主题切换:Dashboard `[t]` 键循环、`VMBENCH_THEME` env、`~/.config/vmbench/config.json` 持久化；公开 TUI 不再提供 `--theme` 参数
- 新组件库 `tui/comp/`:Card / Progress / Spinner / StatusPill / KVGrid / Bar / Sparkline / Header / Footer / Tabs / Toast / Banner / Modal / Table / Layout
- 自适应布局:5 个断点(<80 / <120 / <160 / <200 / ≥200),响应式列宽与卡片网格
- Dashboard:ASCII 横幅 logo + 左 nav + 右 sysinfo 卡片 + 主题徽章
- Running:卡片网格按 category 分组,bubbles spinner + bubbles progress + event log viewport,取消改用居中 modal
- Results:Cards / Grouped / Flat 三 tab,save 成功/失败 toast 反馈
- Compare:两栏 sysinfo 卡片 + delta 表格(`▲ 绿`/`▼ 红`/`=`)
- 新 SuiteConfig 页:preset radio + sections 多选 + speed providers 多选 + route presets 多选
- 新 SuiteRunning 页:section 卡片网格 + 总进度 + spinner + log
- 新 SuiteResults 页：九个 section 使用定制或结构化卡片（Hardware / NetworkInfo / Route / Ping / Speed / IPQuality / Reachability / Mail / Media）
- Suite 入口加入 Dashboard 菜单
- 渲染快照工具 `cmd/vmbench-rendertest/`(build tag `rendertest`),便于无终端环境下生成视觉截图

### Suite 事件钩子

- `suite/options.go` 加 `EventHandler` 与 `Event{Kind, Section, Status, Message, Time}`
- `suite/run.go` 每 section 发 `EventSectionStart/Done/Fail/Skip`,跑完发 `EventSuiteDone`
- TUI suite_running 通过 channel 订阅刷新

### 移除不成熟评分体系

- 删除 `score/` 包
- 删除 benchmark 总分、等级、category score
- JSON/HTML/Console/TUI 改为展示原始指标
- Compare 改为比较 time / throughput / latency

### Suite 增强

- 新增 `ping` section
- 新增 `mail` section
- 新增 `--preset quick|website|proxy|mail`
- 新增 `--speed-provider cloudflare,speedtest_net,speedtest_cn,iperf3`
- 新增 `--only`
- 新增 `--skip`
- 新增 `--ip-version v4|v6|dual`
- Suite JSON/Console/HTML 输出记录本次使用的 preset 和启用 section
- Speed section 按 provider 分组展示 Cloudflare / Speedtest.net / Speedtest.cn / iperf3 的原始测量值和错误
- Speed JSON 增加 `groups[]` 聚合层，保留 `providers[]` 原始层

### 报告调整

- `report.ResultEntry` 保留原始测量字段；当前 schema v2 字段为：
  - `iterations`
  - `median_ms`
  - `samples_ms`
  - `throughput_per_sec`
  - `throughput_unit`
  - `bytes_processed`
  - `ops_processed`
  - `avg_ns_per_access`
  - `detail`
  - `error`

## 历史说明

早期版本曾实验过基于 baseline 的 synthetic score，但由于基线和权重尚不成熟，已移除。后续如需重新引入，应先建立公开、可复现的参考基准和版本化评分 schema。
