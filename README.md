# XCPC 全流程数字化办赛协同平台 (`xcpc-hub`)

`xcpc-hub` 是一套严格遵循 **ICPC Tools / CLICS Contest API (`2023-06` & `2026-01`)** 标准协议、面向国内高校线下/线上程序设计竞赛（ICPC / CCPC / 省赛 / 校赛 / 新生赛）打造的全生命周期数字化办赛协同操作系统。

它无需部署笨重的官方 Java/Open Liberty CDS，即可让任何标准 OJ（如 **DOMjudge**）及国内定制平台（如 **ZJYYCOJ**）无缝驱动官方 **ICPC Resolver、Presentation Client/Admin、ICPC Live v3、CoachView、BalloonUtility**，同时内置全流程本土化赛务协同套件。

## 核心设计原则

1. **考生顺利完赛为第一要务（Offline-First Exam Continuity）**：所有客户端拉取配置后自动加密落盘；中心服务器宕机或网络闪断时，绝不踢出或锁死正在答题的考生，待恢复后自动静默重连补传。
2. **两级精准 NTP 校时**：Go 核心服务端内置标准 NTPv4/SNTP 服务（上游同步公网权威 NTP 池，断外网自动平滑保持），全场客户端启动毫秒级校时。
3. **四条协同总线贯穿五阶段**：统一主数据总线 + 增强型 CDS 事件总线 + WSS 全设备统一远控总线 (`/api/v1/control/ws`) + `XCPC1:` 全介质防伪扫码总线（覆盖屏幕动态 `DEV` 码与气球/打印/桌签/参赛证/证书）。
4. **轻量统一启动器 + 分片 CAS + 同网段 LAN P2P**：机房仅预装 ~2MB 的 `xcpc-launcher.exe`，通过 2MB 内容寻址分片与同机房客户机局域网 P2P 互传完成首次装机与差量热更新，卸载中心 95%+ 带宽。
5. **100% API 开放与 Excel 导出**：全平台操作公开至 `/api/docs`（OpenAPI 3.1 + Scoped Token 保护），所有管理列表支持一键导出 `.xlsx`。

## 目录结构

```text
xcpc-hub/
├── server/                     # Go (CGO_ENABLED=0) 单二进制核心中枢（增强型 CDS + NTP + P2P + 全业务域）
├── web/                        # Vue 3 + TypeScript + Vite + UnoCSS 前端工作区 (admin / portal / screen / rider)
├── clients/
│   ├── launcher/               # Rust 单文件统一启动器 (CAS 分片 + 同网段 LAN P2P + NTP 校时)
│   ├── balloon-printer/        # Python GUI ESC/POS 热敏小票(实时预览/可编模板/双签收) & 代码打印客户端
│   └── exam-client/            # Electron 7阶段锁屏考试端 + Rust N-API 安全模块/探针/SYSTEM WFP 守护服务
├── docs/                       # 协议规范与 ZJYYCOJ 上游协同扩展文档
└── deploy/                     # Docker Compose 与官方 ICPC Tools 中文一键启动脚本包
```

## 构建 Go 单二进制

准备 Go 1.22、Node.js 22、`web/package.json` 指定的 pnpm 版本和 GNU Make。在仓库根目录执行 `make build-single-binary`，Windows 的 MinGW 工具链可用 `mingw32-make build-single-binary`。

构建先按锁文件安装前端依赖，再由 Vite 写入 `server/cmd/xcpc-hub/webdist`，最后编译包含 Vue SPA 的 Go 程序。产物位于 `bin/xcpc-hub`，Windows 上为 `bin/xcpc-hub.exe`。Docker 镜像从仓库根目录执行 `docker build -f deploy/Dockerfile .`，由镜像的前端构建阶段生成嵌入资源。

## 启动 Web 服务

从仓库根目录运行 `./bin/xcpc-hub`。Windows 在 PowerShell 中使用以下命令。

```powershell
.\bin\xcpc-hub.exe
```

打开 `http://localhost:8080/` 进入系统首页。首页汇总赛事门户、后台、下载、大屏、各角色工作台和连接参数。赛事报名、寻座、公开榜单和证书核验位于 `/portal`。HTTP 监听地址可通过 `XCPC_HTTP_ADDR` 配置，启动日志会显示实际监听地址及首页 URL。

首页参数区根据当前浏览器地址显示 Web、CLICS 和设备远控连接地址，NTP 监听配置来自 `/api/v1/time`。[首页源码](web/src/modules/landing/LandingView.vue) · [路由配置](web/src/router.ts) · [Go 服务入口](server/cmd/xcpc-hub/main.go)

## 架构决策与演练报告

- [架构决策与适用范围说明 (SQLite / 单 SPA / 用户态加固 / CGO 规范)](docs/architecture-decisions.md)
- [Wave 4 架构评审记录](docs/wave4-command-screen-review.md)
- [端到端全流程演练报告](docs/e2e-drill-report.md)
