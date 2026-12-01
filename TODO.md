# XCPC-Hub 赛前现场实机彩排清单 (TODO)

> **研发与自动化验证阶段已全部完成**：Wave 1 ~ Wave 6 全栈代码、ADR 架构收敛（[architecture-decisions.md](docs/architecture-decisions.md)）、安全审查 1 项 P0 + 7 项 P1 整改、单二进制 E2E 演练（[e2e-drill-report.md](docs/e2e-drill-report.md)）及全仓库跨语言自动化测试（Go 9 包 + Vue 3 + Rust Launcher/Probe/Guard/Native-Addon + Python 打印端 + Electron 考试端）均已通过。

以下仅保留**依赖真实物理机房、外部官方工具或宿主机环境**的最终现场彩排验收项：

## 1. 官方 Java ICPC Tools & CLICS 实机联调

- [ ] 使用官方 CLICS API 检查脚本对本地 Hub 执行一次完整契约跑测并归档输出。
- [ ] 使用真实历史赛事 NDJSON 事件文件回放，确认官方 `Resolver`、`Presentation Client/Admin` 与 `ICPC Live v3` 直连展示（含首杀、封榜、解封与滚榜）正常。

## 2. 机房物理打印与硬件外设验收

- [ ] 在物理热敏打印机上按现场接口能力分别实测出纸（TCP 9100 / Windows Raw / USB / 串口），核对 58mm/80mm 二维码与条码扫码识别率。
- [ ] 在真实 A4 不干胶标签纸上试打桌签、密码条、名单与签到表 PDF，核对模切边距对齐。

## 3. Windows 机房考试端实机与安全演练

- [ ] 在机房目标 Windows 10/11 环境下以管理员权限安装并验证 `xcpc-guard-svc` 服务启停、异常自恢复与 WFP 网络策略撤销恢复。
- [ ] 在同网段多台实机上执行一次 `xcpc-launcher.exe` LAN P2P 并发装机与增量热更新演练，并模拟中心服务与单机断网确认考试连续性与断网补传。

## 4. 生产宿主机部署与竞态检查

- [ ] 在目标 Linux/Docker 宿主机从干净上下文执行 `docker build -f deploy/Dockerfile .` 与 `docker compose up`，验证数据目录持久化、环境变量覆盖与健康检查。
- [ ] 在具备完整 CGO 工具链的 CI/Linux 环境中单独执行 `CGO_ENABLED=1 go test -race ./...`。
