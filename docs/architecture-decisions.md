# XCPC-Hub 架构决策与适用范围说明 (ADR)

本文档记录 `xcpc-hub` 在落地实施过程中与早期草案的架构收敛决策，作为部署、运维与验收的正式依据。

## ADR-01：嵌入式 SQLite 默认 + 可选 MySQL 8 / PostgreSQL 多引擎支持

- **决策**：核心服务端默认采用纯 Go SQLite（`modernc.org/sqlite` + `CGO_ENABLED=0` + WAL 模式），同时内建纯 Go MySQL 8（`go-sql-driver/mysql`）与 PostgreSQL（`lib/pq`）驱动，通过启动配置文件 `config.yaml`（参考 [config.example.yaml](../config.example.yaml)）或 `XCPC_DB_*` 环境变量切换并配置连接池参数（`max_open_conns`、`max_idle_conns`、`conn_max_lifetime_sec`）。
- **设计边界**：数据库引擎与 DSN 仅在启动配置中指定，不支持在运行时网页配置中心热切换（避免双写脑裂）；管理员可通过 `GET /api/v1/system/db-status` 只读查看脱敏后的数据库类型、延迟与连接池健康度。
- **适用范围**：
  - **SQLite（默认）**：校赛与中小省赛（≤ 500 支队伍），零外部数据库运维、单二进制秒级备份；
  - **MySQL 8 / PostgreSQL（可选）**：千人级以上高并发赛场或多节点高可用部署。

## ADR-02：统一 Vue 3 SPA + 路由懒加载（取代 4 个独立前端工程）

- **决策**：将门户（`/portal`）、管理后台（`/admin`）、大屏（`/screen`、`/screen/command`）、下载中心（`/downloads`）及各角色工作台（`/team`、`/coach`、`/proctor`、`/photo`、`/rider`）收敛于同一 Vue 3 + TypeScript + Vite SPA，按路由分包编译后嵌入 `server/cmd/xcpc-hub/webdist`。
- **理由**：共享同一套 API 客户端、角色会话、NTP 时钟校准与设备远控 WebSocket 模块，避免多端口/多域名 CORS 与版本漂移，确保 `make build-single-binary` 产出完全一致的单二进制交付物。

## ADR-03：Windows 考试端用户态安全边界（不加载未签名内核驱动）

- **决策**：考试端采用纯用户态三件套架构：
  1. Electron 壳 + `secure_browser.ts`（路径级 URL 白名单、弹窗拦截、DevTools 禁用、账号一致性巡检）+ `updater.ts`（HMAC-SHA256 签名与 SHA-256 完整性校验）+ `local_config_store.ts`（离线优先本地加密配置落盘）；
  2. `xcpc-probe`（Rust 环境预检：虚拟机、多屏、网卡、代理与时钟检查）；
  3. `xcpc-guard-svc`（Rust Windows 服务守护与命名管道 IPC）。
- **部署边界**：生产机房默认开启 Secure Boot 且多装有还原卡，**不加载任何未签名内核驱动**；若后续学校机房确有全局低级键盘钩子等需求，可在取得 EV 代码签名证书后按需补充独立 `native-addon`。

## ADR-04：Go 测试与 Race Detector 工具链规范

- **常规构建与测试**：固定使用 `CGO_ENABLED=0 go test -count=1 ./...` 与 `CGO_ENABLED=0 go build`，保证零 C 依赖跨平台可复现。
- **竞态检测（`-race`）**：Go 的 `-race` 依赖 CGO；不可将 `CGO_ENABLED=0` 与 `-race` 同时设置。需要在具备完整 CGO/gcc 环境的 Linux CI 或 MSYS2 环境中单独执行 `CGO_ENABLED=1 go test -race ./...`。
