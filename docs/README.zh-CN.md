# vmbench 中文文档导览

> 面向买机验机、日常使用与论坛晒单的完整图文指南请直接查看仓库首页 **[../README.md](../README.md)**（英文版见 **[README.en.md](README.en.md)**）。本页提供 `docs/` 目录下的技术文档索引与核心约定速查。

![vmbench 三步上手指南](assets/quickstart-guide-zh.png)

## 常用命令速查

```bash
# 一键安装（Linux / macOS，自动校验 SHA-256）
curl -fsSL https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh | bash

vmbench                          # 交互式分屏 TUI（按 r 开跑；无 TTY 时自动执行 CLI 全量测评）
vmbench run                      # 全量 9 项综合测评（默认自动存入本地历史）
vmbench run -q                   # 快速 5 项测评（硬件 + 原生 IP + 测速 + IP 质量 + 流媒体解锁）
vmbench run --share              # 跑完直接上传 VPSHub 生成论坛晒单代码与高清 PNG 长图
vmbench run --only hw            # 仅测硬件算力与磁盘（或 --only media,ip 仅测解锁与风控）
vmbench sysinfo                  # 1 秒查看硬件参数、BBR 与 Balloon/KSM 虚拟化超售底细
vmbench share                    # 免填路径，直接上传最近一次本地测评报告（加 --dry-run 离线预览）
vmbench history                  # 列出本地历史记录（vmbench history <id> 查看，rm <id> 删除）
vmbench update                   # 从 GitHub Releases 原地自更新（加 --check 仅检查版本）
vmbench uninstall                # 干净卸载二进制、用户缓存静态工具与本地历史数据
```

## 核心设计约定

1. **三阶段无干扰调度**：全量测评按 `Stage 1 独占算力与磁盘 I/O` → `Stage 2 7 路控制面网络与解锁并发` → `Stage 3 独占网卡峰值测速` 顺序执行，避免大流量带宽测试抬高延迟与丢包。
2. **公网 IP 默认脱敏**：所有出口（终端、TUI、JSON、HTML、Markdown、本地历史、在线分享、MCP）默认将本机公网 IPv4/IPv6 及其内嵌网段掩码为文档保留段占位地址（`203.0.113.x` / `2001:db8::x`）；仅 CLI 显式传入 `--redact none` 时保留明文并提示风险。
3. **零系统污染与纯 Go 自动兜底**：Linux 缺失 `fio` 或 `sysbench` 时自动拉取固定版本静态二进制到用户缓存目录并校验 SHA-256；离线或工具不可用时自动切换至标注为 `builtin-go` 的纯 Go 测项补齐 CPU、内存与磁盘维度。
4. **原始测量与结构化错误并重**：JSON Schema v2 完整保留每项原始采样、节点目录版本（catalog revision）与结构化失败原因；CLI 退出码区分 `0`（全部成功）、`1`（无可用报告）、`2`（参数用法错误）、`3`（报告已产出但部分子项异常）与 `130`（中断退出并保留已写出部分）。

## 技术与设计文档索引

| 文档 | 内容说明 |
|---|---|
| [../README.md](../README.md) | 仓库主 README：动态演示、9 大维度总览图、场景速查表、双主题晒单与 TUI 快捷键 |
| [README.en.md](README.en.md) | English README (with English GIF demo and visual onboarding guides) |
| [capabilities.md](capabilities.md) | 能力全览：完整 CLI 参数矩阵、硬件工具发现、版本化 Node Catalog、MCP 接入、JSON Schema 与 Go API |
| [product.md](product.md) | 产品定位、目标场景与模块边界说明 |
| [tech-stack.md](tech-stack.md) | 技术栈、目录结构与跨平台静态构建架构 |
| [current-state.md](current-state.md) | 当前版本架构与演进状态梳理 |
| [tui-design.md](tui-design.md) | 分屏响应式 TUI 视觉规范与状态机设计 |
| [score-design.md](score-design.md) | 硬件梯队参考与 IP 风控诊断评分边界说明 |
| [CHANGELOG.md](CHANGELOG.md) | 版本变更记录 |
| [../CONTRIBUTING.md](../CONTRIBUTING.md) | 本地开发环境、构建脚本与贡献指南 |
