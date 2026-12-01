# XCPC-Hub 端到端全流程演练报告

- **演练时间**：2026-12-01
- **运行环境**：Windows 11 x64 / Go 1.22 (`CGO_ENABLED=0`) / Node 22 + pnpm 12.9.1 / Rust 1.94.1 (`x86_64-pc-windows-gnu`) / Python 3.14.2
- **被测产物**：单二进制 `bin/xcpc-hub.exe`（内嵌最新 `webdist`）

## 1. 实时单二进制 HTTP 端到端演练结果

在临时隔离目录启动 `bin/xcpc-hub.exe`（`XCPC_HTTP_ADDR=127.0.0.1:18088`，`XCPC_NTP_ADDR=127.0.0.1:0`），顺序执行完整办赛链路：

| 阶段 | 接口 / 场景 | 实测结果 |
|---|---|---|
| 1. 静态与文档 | `GET /`、`GET /portal`、`GET /api/docs`、`GET /api/openapi.json` | 首页与门户均返回 `200`；`/api/docs` 无硬编码凭据泄露；OpenAPI `3.1.0` 覆盖 **77** 条路由 |
| 2. 时钟服务 | `GET /api/v1/time` | 返回毫秒级服务端时间与内嵌 UDP NTP 监听端口 |
| 3. 建赛与机房 | `POST /api/v1/contests`、`POST /api/v1/rooms/vector-batch` | 成功建立赛事 `drill2026` 与 `2x4` 蛇形编号矢量机房 `room_302` |
| 4. 导入与排座 | `POST /teams/import-csv`、`POST /seats/auto-assign`、`GET /seats/locate?q=202501` | 3 行测试 CSV 正确导入 2 队并报告 1 行空队名错误；自动排座与学号寻座返回准确机位 |
| 5. 物料与签到 | `GET /materials/stickers`、`POST /checkin/advance`、`GET /client-bootstrap` | 输出有效 A4 桌签 PDF（3,250 bytes）；七阶段核验签到通过；下发包确认 `offline_continuity_invariant=true` |
| 6. 赛中与打印 | `POST /stage (RUNNING)`、`POST /prints`、`GET /prints/{id}/pdf` | 推进至 `RUNNING` 并生成带封面码的代码打印 PDF（2,606 bytes） |
| 7. 作用域鉴权 | `balloon` Token 访问 `/proctor/alerts` | 严格拦截并返回 `403 Forbidden` |
| 8. 指挥大屏与导出 | `GET /api/v1/command-center/drill2026`、`GET /export/teams` | 返回竞赛口/系统口/监考口三视角数据；成功导出 Excel `.xlsx`（6,795 bytes） |

## 2. 全仓库自动化测试汇总

- **Go 服务端（7 个包全绿）**：`api`、`bus`、`cds`、`media`、`ntp`、`scan`、`storage`（`CGO_ENABLED=0 go test -count=1 ./...`）
- **Vue 3 前端**：`pnpm exec vue-tsc --noEmit` + `pnpm build`（0 错误）
- **Rust P2P 启动器**：`cargo test --target x86_64-pc-windows-gnu`（9/9 通过）
- **Python 气球打印端**：`python -m unittest discover -v`（7/7 通过）
- **Electron 考试端**：`pnpm build`（含 `verify-release-clean.mjs`）+ `pnpm test`（4/4 通过）
- **Rust 探针 & 守护服务**：`probe`、`guard-service`（2/2 通过并完成 Release 构建）

## 3. 待现场硬件联调项

以下项需在真实机房物理硬件与外部网络环境中完成最终彩排：
- 官方 Java ICPC Tools（`Resolver`、`Presentation Client/Admin`、`ICPC Live v3`）实机直连联调；
- 物理 USB/串口/TCP 热敏打印机出纸与多机同网段 P2P 并发压测；
- Windows 机房管理员权限下 `xcpc-guard-svc` 系统服务安装与断网恢复实机演练。
