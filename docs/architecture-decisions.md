# XCPC-Hub 架构决策与适用范围说明 (ADR)

本文档记录 `xcpc-hub` 在落地实施过程中与早期草案的架构收敛决策，作为部署、运维与验收的正式依据。

## ADR-01：嵌入式 SQLite 默认 + 可选 MySQL 8 / PostgreSQL 多引擎支持

- **决策**：核心服务端默认采用纯 Go SQLite（`modernc.org/sqlite` + `CGO_ENABLED=0` + WAL 模式），同时内建纯 Go MySQL 8（`go-sql-driver/mysql`）与 PostgreSQL（`lib/pq`）驱动，通过启动配置文件 `config.yaml`（参考 [config.example.yaml](../config.example.yaml)）或 `XCPC_DB_*` 环境变量切换并配置连接池参数（`max_open_conns`、`max_idle_conns`、`conn_max_lifetime_sec`）。
- **设计边界**：数据库引擎与 DSN 仅在启动配置中指定，不支持在运行时网页配置中心热切换（避免双写脑裂）；管理员可通过 `GET /api/v1/system/db-status` 只读查看脱敏后的数据库类型、延迟与连接池健康度。
- **适用范围**：
  - **SQLite（默认）**：校赛与中小省赛（≤ 500 支队伍），零外部数据库运维、单二进制秒级备份；
  - **MySQL 8 / PostgreSQL（可选）**：千人级以上高并发赛场或多节点高可用部署。

## ADR-02：统一 Vue 3 SPA + 路由懒加载（取代 4 个独立前端工程）

- **决策**：公众门户（`/`）、控制台（`/console`）、移动工作台（`/m`）和大屏（`/screen/venue`、`/screen/command`）收敛于同一 Vue 3 + TypeScript + Vite SPA，四个表面各有独立布局，按路由分包编译后嵌入 `server/cmd/xcpc-hub/webdist`。信息架构见 [docs/report/03](report/03-信息架构与导航.md)。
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

## ADR-05：权限只来自角色绑定，接口逐条声明权限码

- **决策**：控制台和业务 API 的权限只来自 `user_role_bindings`（12 个预置角色 + 自定义角色，按赛事 / 机房 / 院校 / 队伍限定范围）。每个接口在注册时用 `requirePermission(权限码)` 或 `requireAnyPermission([...])` 声明所需权限；服务端据此自动生成 `/api/openapi.json` 中的 `x-permissions`。
- **废止**：旧的“按模块放行”中间件 `requireScopedStaff` 及其模块映射表；运行时根据 `portal_users.role` 推断权限的回退逻辑。前者让拥有模块内任一权限的人可以调用该模块全部旧接口；后者让角色绑定无效的账号默认获得“赛事主管”权限。
- **保留**：`portal_users.role` 字段仍用于 CLICS 层判断调用方能否看到未封榜数据。无法识别的角色一律视为 `public`（最小权限）。升级时，已有账号由迁移程序一次性转换为角色绑定。
- 详细接口清单与迁移对照见 [docs/report/18](report/18-旧版兼容清理与接口规范.md)。

## ADR-06：一个功能只保留一个接口

- **决策**：新接口替代旧接口后，旧接口直接删除，不保留并行的兼容路径；前端旧网址也不再保留跳转。请求字段名以前后端约定的单一名称为准（例如批量指令的目标统一为 `device_ids`）。
- **理由**：并行接口会绕过新接口上的校验（例如“只能推进到下一阶段”“确认违规需要纪律裁判与理由”），且前后端各自猜测字段名，导致功能在界面上静默失效。

