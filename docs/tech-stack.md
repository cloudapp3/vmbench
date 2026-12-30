# vmbench 技术栈

> 最新实现快照与运行语义，见 [`current-state.md`](current-state.md) 与 [`CHANGELOG.md`](CHANGELOG.md)。

## 语言与运行时

| 项目 | 说明 |
|---|---|
| 语言 | Go 1.26.10 |
| CLI | 标准库 `flag` |
| TUI | Bubble Tea / Lip Gloss |
| 界面国际化 | nicksnyder/go-i18n v2 + 内嵌 TOML 目录（`i18n/messages/<locale>/`，渲染层翻译，数据层 token 恒为英文） |
| 系统信息 | gopsutil |
| 流媒体解锁 | oneclickvirt/UnlockTests（Apache-2.0，`executor.RunStructured` 结构化输出） |
| 回程线路分类 | oneclickvirt/backtrace（Apache-2.0，`bk.RunRouteReport` + 内置 AS prefix 数据） |
| BGP/RDAP 归属 | oneclickvirt/backtrace/bgptools（Apache-2.0，RIPEstat + PeeringDB 关系查询） |
| NAT 类型 | oneclickvirt/gostun（Apache-2.0，STUN RFC3489/5389 行为探测） |
| 平台深度信息 | 自研 /proc+/sys 读取（uptime/load/swap/balloon/KSM/TCP 调优/嵌套虚拟化/HugePages），无新依赖 |
| 报告 | Console / JSON / HTML |
| MCP Server | 标准库 JSON-RPC over stdio，暴露给大模型客户端 |

## 当前架构

```text
vmbench/
├── bench/              # workload 接口、runner 与网络 probe
│   ├── netio/          # identity/reachability/ping/route/speed/ip/media/mail probe
│   └── runner.go
├── catalog/            # 外部工具 workload registry + parser
├── nodecatalog/        # embedded snapshot、strict loader、Ed25519 update、health
├── history/            # 原子本地报告存储
├── cmd/
│   ├── vmbench/        # CLI/TUI 入口
│   │   ├── mcp.go      # vmbench mcp serve 入口
│   └── vmbench-rendertest/ # TUI 渲染快照(build tag rendertest)
├── mcp/                # MCP JSON-RPC stdio server + tools/list/tools/call
├── report/             # JSON/HTML/console/compare
├── checkup/            # VPS checkup（测评）+ section events
├── checkupcompare/     # checkup raw metric alignment + compatibility gate
├── share/              # 报告分享管道（Prepare 投影/脱敏/inventory）+ paste provider 上传
├── sysinfo/            # 系统信息采集
├── tui/                # Bubble Tea TUI
│   ├── theme/          # 8 主题 + AdaptiveColor
│   ├── comp/           # 组件库:card/progress/spinner/...
│   ├── dashboard.go
│   ├── running.go / results.go / compare.go
│   ├── config_page.go / checkup_summary.go / checkup_results.go
│   └── config.go       # TUI 主题持久化
├── run.go              # RunCore 编排
├── config_validation.go # run 共享校验/归一化 + catalog resolve
├── emit.go             # 事件发射
├── events.go           # Event 类型
├── options.go          # run 参数数据模型与内部默认值
```

## MCP 架构

`mcp/` 包实现轻量 MCP JSON-RPC server，当前只支持 stdio transport：

```text
cmd/vmbench/mcp.go
  -> mcp.ServeStdio(ctx, stdin, stdout, stderr)
     -> initialize / ping / tools/list / tools/call
        -> vmbench_capabilities
        -> vmbench_sysinfo  -> sysinfo.Collect
        -> vmbench_run      -> vmbench.RunCore | checkup.Run（按 section 集合分流）
```

实现约束：

- 不新增第三方依赖，避免扩大 release 体积和供应链风险。
- stdout 只写 JSON-RPC response；stderr 用于 server 诊断。
- tool input schema 使用 enum 限定 section、preset、hardware tool 和 speed provider。
- CLI、TUI、MCP 复用同一测评参数归一化/校验契约；各入口按场景暴露字段子集，TUI 覆盖 iterations、timeout、hardware tools、speed providers（含三网 provider）、iperf hosts、IP version、sections、route selection、media sets、IP quality sources、`catalog_source`、`catalog_revision`，CLI/MCP 另可传 filter 等自动化参数。
- Go TUI 在低于 40 行时为 Config、Running、CheckupResults 切换紧凑布局；`80x24` 下使用当前字段卡或逐 section 单行摘要，并保持完整卡片布局用于更高终端。
- catalog source 只接受 `embedded`、`auto` 或显式路径；revision pin 在探测前校验。
- MCP 默认 `iterations=1`，不带 section 参数时 `vmbench_run` 只跑 `hardware`（与 CLI 默认一致）。
- 省略 `timeout_ms` 时默认 5 分钟；显式非正或超出 15 分钟上限的 iterations/timeout、非法 regex，以及混入未知值的 section/provider/tool/route preset 数组都会使整个 tool call 校验失败，不启动测量。
- `Server` 内部有运行互斥锁，同一时刻只允许一个 benchmark。
- tool 返回 MCP `content` 文本摘要和 `structuredContent` 结构化报告。测量失败时仍保留完整 `structuredContent.report`，并设置 `isError=true`；参数校验失败只返回错误文本和 `isError=true`。

首批 tools 不做 report 缓存、HTTP transport、progress notification 或 cancel API；这些能力可作为后续阶段补充。

## Benchmark 数据模型

`bench.RunDetail` 保留测量值：

- `iterations`
- `median_time`
- `samples`
- `throughput`
- `throughput_unit`
- `bytes_processed`
- `ops_processed`
- `average_latency_ns`
- `detail`
- `error`

报告层 `report.ResultEntry` 转成 JSON-friendly 字段：

- `iterations`
- `median_ms`
- `samples_ms`
- `throughput_per_sec`
- `throughput_unit`
- `bytes_processed`
- `ops_processed`
- `avg_ns_per_access`
- `latency_p99_ns`（可选，仅实现 `LatencyPercentileWorkload` 的 workload，如 fio）
- `detail`
- `error`

`bytes_processed` / `ops_processed` 是可选累计量：只有 workload 通过 `ProcessedMetricReporter` 明确声明 `ProcessedBytes` / `ProcessedOperations`，且所有成功 sample 的语义一致时才写入。dd 与 HTTP download/upload 可写累计 bytes，sysbench memory latency 只有解析到 total events 时才写 ops；events/s、IOPS、MB/s、score、latency 或其他语义未知值不会被猜测到任一字段。

报告根节点使用 `schema_version: 2`。`run` 报告固定 `scope=hardware`、`extensions=false`，不再输出 `iperf_hosts` 与 catalog provenance 字段；旧版本网络报告中的这些字段仍可被 history 解析。评分以独立派生层回归：`score/` 包的 `Evaluate` 为确定性纯函数（版本化基线 + 覆盖率披露，见 `docs/score-design.md`），报告本身仍只含原始指标。

Runner 行为：

- workload 始终串行、隔离执行，不并发不同 benchmark，也不修改进程级 `GOMAXPROCS`、GC 或线程绑定状态。线程数和队列深度由 sysbench/fio/OpenSSL/WinSAT 各自参数定义。
- 硬件 workload 使用请求的 1-9 次迭代并聚合中位数；`bench/netio` workload 通过 `IterationLimiter` 限制为一次真实探测（测评场景），并在结果中记录实际 `iterations: 1`。
- `vmbench` 根命令统一承载硬件基准与综合测评：不带 `--preset`/`--only`/`--skip` 只注册外部工具硬件 workload（run 报告），选择网络 section 后走 `checkup.Run`（测评报告）；网络诊断（route/speed/IP 质量等）都在同一命令面上。
- CLI 对非法 filter/iteration/tool 直接返回参数错误（退出码 2）；没有可用报告产出返回 1；报告已写出但存在失败 workload / section 返回 3；Ctrl+C / SIGTERM 优雅取消后返回 130（部分报告保留）。
- `OnWorkloadStart` 在每个 workload 的首个 sample 进入前同步触发，`OnWorkloadDone` 在该 workload 返回后立即触发；`RunCore` 据此逐项发射 `checkup_start` 与 `checkup_done` / `checkup_fail`，不等待整批结束。同名 workload 也会逐项发射，不按名称去重。

## Hardware 外部工具模型

硬件 section 只注册外部工具 workload：

| 维度 | 工具 | 指标 |
|---|---|---|
| CPU | `sysbench cpu` / optional `geekbench` / optional `winsat cpu` | events/sec / upstream score / MB/s |
| CPU crypto | `openssl speed`（每项默认 2 秒，优先 EVP 与单一 16 KiB 块长） | MiB/s |
| Memory | `sysbench memory` read/write/rnd-read / optional `stream` / optional `mbw` / optional `winsat mem` | MiB/s / ops/s / ns/op / MB/s |
| Disk | `fio` 4K random read/write Q1/Q32 + 1M sequential read/write Q1/Q8 / optional `dd` / optional `winsat disk` | MiB/s / IOPS / ns/op / MB/s |

`catalog.ExternalHardwareDefinitionsForTools` 按 `hardware_tools` 注册外部工具 workload。默认值按平台选择：Linux 为 `sysbench,openssl,fio`，macOS 为 `openssl`，Windows 为 `winsat`；其余 adapter 可通过 `--hardware-tool` 显式启用。`catalog.MissingHardwareToolsForFilter` 先用与 runner 相同的 Definition Name/Category 正则语义筛选 adapter，再解析实际命令；`run` 路径和启用 hardware 的测评（CLI 与 TUI）在启动前先对缺失且可下载的工具执行自动下载（见下）。CLI 随后在 stderr 提示仍缺失的工具，并在 Linux 上给出已知的 Debian/Ubuntu 包安装命令；TUI 用 toast 披露下载结果，受影响 workload 的错误仍写入报告。预检只提前暴露环境问题：受影响 workload 仍作为 `error` 写入 console/JSON/HTML/TUI，不会被静默跳过。`MissingHardwareTools` 保留为无 filter 的兼容入口。

Linux 默认集中的 `sysbench` 内存 workload 拆为顺序读带宽、顺序写带宽、随机读延迟三项；`fio` 磁盘 workload 拆为 4K random read/write Q1/Q32 和 1M sequential read/write Q1/Q8 八项。runner 会在每次 iteration 后采集外部工具解析出的吞吐和延迟，再对样本取中位数，避免多次迭代时只使用最后一次外部工具解析值。可选 `dd` read 在 Linux 使用 `iflag=direct` 避免页缓存产生虚假吞吐；其他平台无法保证 uncached direct read，因此 fail-closed 并提示改用 fio。

外部工具解析顺序：

1. `PATH`
2. Linux 下检查**解析后的 vmbench 可执行文件相邻位置**：`<exe-dir>/binaries/<tool>_<arch>`，其次 `<exe-dir>/<tool>_<arch>`
3. Linux 下检查用户缓存目录 `os.UserCacheDir()/vmbench/binaries/<tool>_<arch>`（固定版本工具的自动下载目录）
4. 工具缺失时写入结构化 `error`

当前工作目录中的 `binaries/` 不参与工具发现。官方源码与 release 主包默认不内置第三方 benchmark 二进制，避免许可证和可追溯性风险；取而代之的是两层下载机制，资产同源：本仓库稳定 `tools` release tag 的独立静态构建（当前为 fio 与 sysbench，Linux amd64/arm64），下载流按 `toolbin` 包内编译期 SHA-256 pin 校验，失败 fail-closed，安装到用户缓存目录且不改动系统软件包：

1. **启动前自动下载**（`toolbin.Ensure`，CLI 与 TUI 共用）：预检发现缺失且可下载的工具时，在 run/checkup 启动前自动下载（整趟 45s 预算，单工具失败继续下一个，全部结果在输出/toast 中披露）。下载失败或被关闭（`--no-tools-fetch`、`VMBENCH_NO_TOOLS_FETCH`）时回退为仅提示——受影响 workload 记结构化 `error`，退出码不受影响。`VMBENCH_TOOLS_URL` 可指定镜像 base。
2. **纯 Go 兜底**：默认硬件工具不可用时，对应维度可由 `bench/builtin` 提供带来源标注的测量。

资产由 `scripts/build-tools.sh` 从 pin 版上游源码构建，升级需重建资产并同步更新 pin；许可证与源码提供义务见 `docs/THIRD-PARTY.md`。

## Network Probe 可靠性

- `network_info` 通过显式网络 section 获取公网 IPv4/IPv6、ASN/provider/location，并只输出可验证的 `direct` / `translated` / `unknown` NAT 结论。补充探测并行执行，观测到的公网 IP 均直绑本机网卡时跳过 STUN。hardware-only `run` 不会因此发起公网请求。
- `reachability` 以受限并发探测内置 website HTTPS 与 Telegram DC TCP 目标，逐项保留 protocol、endpoint、latency、HTTP status 和 error。
- Linux 回程探测优先使用进程内 TCP，再尝试 ICMP，最后回退系统工具。每个结果记录实际 `resolved_target`、`destination_reached`、`probe_protocol`、`probe_tool` 与 `status=ok|partial|error`。符合骨干确认条件时，测评 section 可将该线路计为 `backbone-confirmed`，原始探测行仍保留未到达状态。
- 回程按内置最长前缀匹配库识别三网、教育网 `AS4538`、科技网 `AS7497` 及主流国际/亚太上游，并在 Stage 2 汇总本机地区与大包延迟做四档（精品/优化/普通直连/绕路）判定；默认回程排除挂在专网内的 4809/9929/58807 靶点。
- 流媒体单项超时归入 `timeout`，并可在剩余时间允许时重试一次。报告通过 `media.result.summary.timeout` 单独统计超时。
- `internal/netx` 的 `VMBENCH_DNS_MODE=auto|system|doh` 控制使用系统解析器或内置 DoH。`auto` 在系统解析故障时回退，正常的 NXDOMAIN 照常返回。
- Net Ping 使用 `tcp-connect/go-net-dialer` 实际探测证据；connect 成功与 TCP RST（包括 connection refused/reset）都证明目标已响应，计入 RTT/received 而不算丢包。逐目标 `connection_state` 为 `open|refused|mixed|no_response`；真正的 timeout/无响应才计入 loss。全部目标失败时返回非 nil 聚合错误，同时保留结构化 results，成功结果的 0 latency/jitter/loss 仍显式序列化。TCP 全静默（0 open、0 RST）的目标走系统 `ping`（iputils/BusyBox/macOS/Windows 各自参数，Windows 含本地化输出）ICMP echo fallback：解析带 `ttl=` 的回包行取逐次 RTT，成功后改记 `icmp-echo/system-ping` 证据；ping 缺失或 ICMP 无响应时维持 TCP error。
- Mail 与 IP Quality 的端口证据复用同一顺序 TCP 探测器，避免同时连接 `portquiz.net` 的多个端口触发突发限制；每项状态严格分类为 `open|refused|timeout|error`。DNS 解析超时属于探测 `error`，不会伪装成端口 `timeout`。
- 省级延迟在 `ping.province_matrix` 记录目录版本、地址族、逐格实际协议和载荷。Linux 用 `TCP_INFO` 确认载荷已被 ACK 并读取平滑 RTT，降级结果保留各自的协议。Compare 按地址族、协议、目标和目录版本检查兼容性。
- `global` 使用版本化下载镜像，并发预探测镜像的 TCP 握手延迟并优先使用可达的低延迟镜像。每区的镜像共用 32 MiB 响应体预算和 3.5 秒传输窗口。吞吐进入稳定区间后可以提前结束。TCP 握手延迟缺失时单独保留下载带宽。
- 内置 IP Quality 在 `ip_quality.result` 追加 `usage`、`databases`、`risk_factors`，供 CLI、TUI、MCP、报告与晒单使用。
- IP Quality 采用 fail-closed：元数据、公网 IPv4、DNSBL 或 Port 25 探测未得到确定结论时保留 detail/error，但不生成 0-100 `score`。只有输入完整且各项得到确定结果时才计算业务风险分。
- DNSBL zone 并发查询；Cloudflare upload 使用流式请求体，避免为 50 MiB 上传数据分配同等大小内存。

## Versioned Node Catalog

`nodecatalog/` 管理只包含数据的节点快照：

- Manifest：`schema_version`、`revision`、`generated_at`、`expires_at`、`nodes[]`
- Node：稳定 `id`、`name`、`kind`、`region/city`、`carrier/asn`、`ip_family`、`protocol`、`endpoint/port/url`、`traffic_bytes`、`source`；download 的 `traffic_bytes` 是响应体读取上限
- kind：`download`、`upload`、`route`、`ping`、`route_ping`

加载模式为 `embedded`、`auto`、显式 JSON path。默认 `embedded` 保证离线确定性；`auto` 每次 best-effort HTTPS 拉取（镜像链顺序尝试、共享 5s 超时、非最后镜像 2s 软帽、严格 schema 校验），成功即用并原子写 cache 作离线兜底，一切失败静默回退 cache→embedded。`--node-revision` 是精确 pin，任何候选 revision 不匹配都会在 probe 前失败。过期 snapshot 产生 warning，但不会静默替换数据。报告中的 source 规范化为 `embedded|auto|remote|path`（`remote` 表示本次拉取成功），真实本地路径只出现在管理 CLI 的 `path` 字段，避免泄露 home path。

`auto` 的信任根是 HTTPS（TLS）+ 严格 schema decoder，与 ECS 融合怪的分发模式相同：镜像链（`DefaultManifestURLs`：raw.githubusercontent → jsDelivr → gh-proxy → spiritlhl CDN）只是分发端点，前缀代理被恶意替换内容的影响面限于测试目标指向（无代码执行、无凭据泄露，且 schema 校验兜底结构）。需要端到端强保证时可调用 `nodecatalog.Update`：它要求调用方显式提供 Ed25519 trust root 和 detached signature，签名覆盖 manifest 精确字节，通过后原子写入 user cache（Unix mode `0600`）。`nodecatalog.Verify` 可单独验证 detached signature。当前 embedded snapshot 覆盖全球 download，以及广州/北京/上海/成都、三网、CERNET、CSTNET 和 IPv6 route/ping 证据。

## Self-Update

`selfupdate/` 实现从 GitHub Releases 自升级，仅用标准库（`net/http`、`crypto/sha256`、`archive/tar`、`archive/zip`、`compress/gzip`）：

- 发现：`GET {APIBase}/releases/latest`（或 `/releases/tags/{tag}` 固定版本），解码 `tag_name`/`draft`/`assets[]`；draft、空 tag、固定 tag 不匹配一律 fail-closed。`APIBase` 默认官方仓库，可用 `--api-url` 覆盖（镜像/测试）。
- 版本比较：手写数字点分比较（去 `v` 前缀、缺位补 0、数值非字典序），不引入 semver 依赖；非数字组件（`dev`、`-rc1`）一侧视为更旧，dev 构建恒提示可更新。
- 下载与校验：归档流式落盘同时计算 SHA-256（`io.MultiWriter` + `LimitReader` 上限 256MiB），与同一 release 的 `checksums.txt`（1MiB 上限，sha256sum 格式）比对；校验失败删除临时文件且不动目标。信任模型与 `install.sh` 相同——checksums over TLS，release 资产无签名（与 nodecatalog 的强制 Ed25519 不同）。
- 资产命名：`vmbench-<ver>-<GOOS>-<GOARCH>.tar.gz`（Windows 为 `.zip`），二进制位于归档根目录；GOOS/GOARCH 可注入，Linux 上可测 Windows 分支。
- 替换：解出二进制写入目标同目录隐藏临时文件（保留现有 mode，缺省 `0755`）、`Sync` 后 rename 覆盖（复用 nodecatalog `atomicWrite` 的模式）；Windows 先把在用二进制移到 `.old` 再 rename，尽力清理。权限不足时包装为 `ErrTargetNotWritable`，CLI 层提示包管理器/`--dest` 替代。
- 请求统一携带 `User-Agent: vmbench/<version>`；`GITHUB_TOKEN`/`GH_TOKEN` 作为 bearer token 附带 install.sh 同款 GitHub API 头。

## Uninstall

`uninstall/` 与 `install.sh --uninstall` 的委托协议配套：安装脚本探测 `vmbench uninstall --help` 退出码 0 即委托二进制卸载（并在委托前 fail-closed 地停掉手动创建的 native service），探测失败退回 shell 清理。包内是 `Plan → Execute` 两段：Plan 解析数据根（`history.DefaultRoot`，忽略 `VMBENCH_HISTORY_DIR`，重定向目录标记为保留）、TUI 配置（`tui.ConfigPaths`，`VMBENCH_CONFIG` 重定向时只删文件不删目录）、toolbin 缓存根（`~/.cache/vmbench`）与运行中二进制（排最后），同时产出 dpkg/rpm 归属警告与手动 service unit 提示；Execute 对每项删除前重验（拒绝 symlink、非目录、受保护路径；已消失路径幂等跳过），二进制仅在其余项全部成功后删除，失败即保留以便重跑。保护名单覆盖系统根目录（`/`、`/etc`、`/usr` 等）与 `$HOME`。Windows 经分离 `cmd /c ping` 延迟删除运行中的 exe。

## 测评 Sections

```text
hardware
network_info
route
ping
speed
ip_quality
reachability
mail
media
```

对应 CLI：

```bash
vmbench --preset quick|website|proxy|mail
vmbench --only ping,mail
vmbench --skip media
vmbench --ip-version v4|v6|dual
vmbench --quiet --json-out checkup.json
```

`checkup.Run` 先单独运行硬件，再并行执行网络信息、回程、延迟、IP 质量、网站可达性、邮件和流媒体，所有诊断结束后单独测速。Mail 与 IP 质量在同一测评内共享一次邮件端口探测。fio 在每个挂载点共用一个临时文件，工作负载批次结束时清理。

CLI 默认通过 `checkup.Options.OnEvent` 把 `section.start`、完成/失败状态和 `checkup.done` 实时写到 stderr。回调串行触发，并行 section 的完成顺序由实际进度决定。JSON/HTML 输出路径和 stdout console 内容不受进度文本污染；`--quiet` 只关闭这条进度流。

`--preset` 在 `checkup.Options.Preset` 中记录，并在 `Config.preset` 输出到 JSON/HTML/Console。预设提供 section 和探测默认值。 `full` 与 `proxy` 将延迟范围设为 `all`、测速 provider 设为 `cloudflare,global`，显式参数优先。

| Preset | Sections |
|---|---|
| `quick` | `hardware,network_info,speed,ip_quality` |
| `website` | `hardware,network_info,route,ping,speed,ip_quality,reachability,mail` |
| `proxy` | `network_info,route,ping,speed,ip_quality,reachability,media` |
| `mail` | `network_info,route,ip_quality,mail` |

优先级：

1. `--preset` 选择默认 section 集合。
2. `--only` 会覆盖 preset 的 section 集合。
3. `--skip` 和 `--no-*` 在最终 section 集合上继续关闭指定 section。
4. `--ip-version`、`--route-presets` 等显式参数优先于 preset 默认值。

`speed` section 还支持 `checkup.Options.SpeedProviders`：

| Provider | 说明 |
|---|---|
| `cloudflare` | Cloudflare 多线程下载 + 上传 |
| `speedtest_net` | Ookla Speedtest CLI JSON |
| `speedtest_cn` | speedtest.cn 兼容 CLI JSON |
| `iperf3` | 用户提供的 `--iperf-host` |

默认只启用 `cloudflare`。选择多个 provider 时，顶层 `speed.summary` 的 `aggregation` 为 `best_per_metric`，表示下载、上传、延迟可能分别取自不同 provider，不能把它解读为一次单节点测量。

输出结构：

- `speed.summary`：单 provider 汇总，或多 provider 的 `best_per_metric` 汇总
- `speed.groups[]`：按 provider 聚合后的分组结果
- `speed.providers[]`：每个 provider 的下载 / 上传 / 延迟 / 状态 / 错误
- `config.speed_providers`：本次启用的 provider 列表

测评只把 enabled 且 `status=ok` 的 section 视为成功。enabled section 的空状态、`skipped`、`partial`、`error` 都使 `CheckupReport.HasFailures()` 为 true、总体 `status=failed` 并发射 `section.fail`；只有 disabled section 发射 `section.skip` 且不单独构成失败。没有任何 enabled section 也视为失败。

`Options.Timeout` 默认 5 分钟。hardware 将它作为每个 workload 的 timeout，不再额外套 section deadline；其余网络 section 各自从调用方 context 派生 section timeout，deadline/cancel 会覆盖 section 为 `error` 并写入结构化 message，调用方更早的 deadline 始终优先。选择 iperf3 provider 却没有可用 host 时，speed provider/section 直接返回 error。

## Sysinfo Context

`sysinfo.Collect(ctx)` 将调用方 context 传给各平台 collector；已取消的 context 会立即返回结构化 warning。所有外部命令使用该 parent context，并额外设置最长 30 秒的子超时，因此调用方 cancel/deadline 可以提前终止 sysinfo 采集。`system.virtualization` 通过 gopsutil host 信息和 Linux/macOS/Windows fallback 输出 best-effort `system/role`，采集失败保留 warning。

## 事件系统

vmbench workload 事件:

| EventKind | 触发时机 |
|---|---|
| `checkup_start` | 每个 workload 首个 sample 进入前；同名实例也逐项触发 |
| `checkup_progress` | 迭代进度 |
| `checkup_done` | 当前 workload 完成后立即发射 |
| `checkup_skip` | workload 跳过 |
| `checkup_fail` | workload 失败 |
| `bench_done` | run 完成 |
| `bench_log` | 警告/日志 |

测评 section 事件(`checkup.Event`):

| EventKind | 触发时机 |
|---|---|
| `section.start` | section 启动 |
| `section.done` | section 完成且 status=ok |
| `section.fail` | enabled section 完成但 status≠ok（包括 skipped/partial/error/空状态） |
| `section.skip` | section 未启用 |
| `checkup.done` | 全部 section 完成 |

事件只携带原始 metric,不携带总分/等级。TUI 通过 `checkup.Options.OnEvent` 回调订阅，CLI 则用同一回调在 stderr 输出 section 生命周期；`--quiet` 时不安装 CLI 进度回调。

## 报告与本地历史

- JSON：机器可解析
- HTML：人类可读
- Console：终端表格
- `report` 与 `checkupcompare` 保留原始指标对齐逻辑，供后续网页端调用
- History：本地 add/list/show/delete

测评 JSON 使用 schema v2 envelope：`schema_version=2`、`report_kind=checkup`（pre-v0.11.0 写 `suite`，读取时兼容）、唯一 `report_id`、app build、system、UTC timestamps/duration、规范化 config、catalog provenance 与九个 section。旧 `version=1` 和 Unix time 字段继续保留，避免破坏旧 consumer。测评 HTML 从同一结构渲染硬件 workload、network identity、route hops、ping、provider-level speed、IP quality、reachability、mail、media、warning/error；network-only 测评也包含 system/app/catalog 元数据。CLI 的 JSON/HTML 导出在目标同目录创建 mode `0600` 临时文件，写入后执行 fsync 并 rename 替换，最终再次收紧为 `0600`；非 Unix 平台还依赖系统 ACL。

对比规则：

- time：越低越好
- latency：越低越好
- throughput：越高越好

Benchmark Compare 会忽略带 `error` 的 metric；`ms avg` 按 latency 处理（越低越好）；throughput 单位不兼容时不计算 delta。迭代次数、mode、scope、hardware tool 或 iperf host 选择不同，或单份报告出现重复 workload 时会输出可比性警告。

测评 Compare 同时检查 unit、实际 protocol/IP family、provider/probe tool、target/node identity，以及节点型指标所需的 catalog revision。只有全部兼容才计算 delta；不兼容时仍对齐展示原始值，并输出明确 reason/warning。Route 指标额外要求逐项显式为 `status=ok` 且 `destination_reached=true`，缺少新到达证据的旧报告 fail-closed 为 unavailable。HTTP status 等分类码不参与百分比 delta。硬件 time/latency 越低越好、throughput 越高越好；route hop count 等中性证据只展示，不伪造“提升”。不同 report kind 不允许混合比较，IP Quality PortProbe 的状态门禁不会影响未知扩展 section。

Mail Compare 只比较 `status=open` 的成功连接延迟；`refused/timeout/error` 的耗时分别是拒绝响应、超时阈值或失败开销，不作为可比较 latency。

`history/` 按平台 data directory 保存独立 JSON record，使用临时文件 + fsync + rename 原子落盘；Unix 目录 mode `0700`、文件 mode `0600`，其他平台依赖系统 ACL。`--save-history` 可从基准/测评直接写入，`--history-tag` 只作标签。

## 分享（share/）

`share/` 是唯一的上传出口，stdlib-only，两个面：

- **管道（Prepare，纯函数无网络无 FS）**：`history.Inspect` 分型 run/checkup（含 legacy `suite`）→ 解码 typed struct → `redact.Apply` 复用报告层脱敏（幂等，从报告自身收割本机公网地址）+ share 特有的结构化 hostname 掩码 → 投影（`text` 复用两侧 `WriteMarkdown` + 尾注；`json` 为脱敏 JSON 本体）→ 512 KiB 体积护栏（`TooLargeError`，拒绝而非截断）。`Inventory` 记录实际脱敏计数（绝不回显原始地址），尾注与 stderr 用同一 Summary——只陈述真实发生的事。
- **上传（Upload）**：provider 适配器 + fallback 链。仅 https、单次 30s 超时、无 provider 内重试、响应体 1 MiB 上限、UA `vmbench/<version> (+repo)`。

| Provider | 协议 | 端点 |
|----------|------|------|
| `bench_hub`（首选） | JSON POST，回执包含页面与卡片 URL、验真状态 | `https://vpshub.bestcheapvps.org/api/bench/report`（`VMBENCH_SHARE_URL` 或 `VMBENCH_HUB_URL` 可覆盖） |
| `dpaste` | form POST（content/lexer=text/format=json/expiry_days=365），JSON 响应取 `url` | `https://dpaste.org/api/` |
| `0x0` | multipart `file` 字段，响应体即 URL | `https://0x0.st` |
| `paste_rs` | raw body POST，响应体即 URL | `https://paste.rs` |
| `custom` | raw body POST，响应首行为 URL | `--share-endpoint`（仅 https，必填） |

默认链按表格顺序尝试前四家。网络错误、HTTP 5xx、403、429 和首选服务的 404 进入下一家。其他 4xx、不可解析响应和超限响应结束尝试。逐家 `Attempt` 记录供 stderr 汇总。MCP v1 不暴露 share 工具。

CLI 随测分享在测前向 `/api/bench/init` 请求会话。上传 VPSHub 时用 `X-VMBench-Session` 传会话令牌，用 `X-VMBench-Tag` 传机型标签。令牌只用于 VPSHub 适配器。

`webviewer/` 提供独立 `vmbench-hub` 的 HTTP handler。结构化 JSON 会在服务端再次脱敏，再渲染卡片并提供 Markdown 和 JSON 下载。Markdown 输入会直接作为文本报告保存，依赖客户端脱敏。

`vmbench checkup` 与根命令共用参数解析。CLI 终端输出可通过 `--verbose` 展开诊断，机器仍读取原始 JSON。控制台、Markdown、TUI 和 WebViewer 共用测评摘要，硬件档位和单位换算只在渲染时应用。随测 `--share` 与 TUI 分享在同一回退链内为 `bench_hub` 选择 JSON，为文本服务选择 Markdown。

## 构建一致性

`sh/build.sh` 显式设置 `CGO_ENABLED=0` 后把产物构建到临时目录（默认 `${TMPDIR:-/tmp}`，可用 `VMBENCH_OUTPUT_DIR` 覆盖），与 GoReleaser 的无 CGO 构建策略保持一致，避免本地验证产物意外依赖宿主动态库。

## 许可证注意

vmbench 采用 MIT。借鉴其他项目时可以参考功能设计，但不要直接复制 GPL 项目的代码。
