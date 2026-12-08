<h1 align="center">xcpc-hub</h1>
<p align="center"><strong>面向 ICPC、CCPC 与高校程序设计竞赛的自托管赛务平台</strong></p>
<p align="center">
  <a href="#项目愿景">项目愿景</a> ·
  <a href="#功能">功能</a> ·
  <a href="#架构">架构</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#许可">许可</a>
</p>

## 项目愿景

组委会、监考员和志愿者需要围绕同一份赛事数据完成报名、排座、监考、气球配送和颁奖。`xcpc-hub` 将在线评测系统（OJ）的赛事数据接入赛务平台，让各角色按分工处理现场工作，减少在赛务表格、榜单和机房终端之间重复录入。

**判题由上游 OJ 负责，Hub 负责赛务协同。** 中心服务持久化赛事数据和事件，为公众门户、工作人员、大屏与设备提供各自的入口。考试端以配置可缓存、短暂断网时保留答题状态为设计目标。

> [!IMPORTANT]
> **开源筹备中 · 仅供隔离环境试用。** 实时画面推流、事件录制回放和部分设备指令仍在实现中（见 [第一轮验收报告](docs/report/17-验收报告.md) 与 [清理说明 §5](docs/report/18-旧版兼容清理与接口规范.md)）。请使用虚拟赛事数据，并将试用服务绑定到本机或隔离网络。正式办赛前需完成目标赛场的端到端演练。

## 功能

| 阶段 | 赛务能力 |
| --- | --- |
| **赛前** | 公开报名、队伍 CSV 批量导入及逐行错误报告、上游账号映射、矢量机房图、自动排座、寻座和赛场物料生成 |
| **赛中** | 公开榜单与封榜视图、气球小票与签收、代码打印、签到与换座、设备状态、监考告警、选手求助及赛场广播 |
| **赛后** | 赛事事件回放、滚榜和颁奖数据、证书生成与公开核验、赛务数据导出为 Excel |

- **评测与播控** · 支持标准 CLICS 赛事源（如 DOMjudge）、ZJYYCOJ 适配和本地 NDJSON 回放。服务端对外提供 CLICS `2023-06` REST API、支持 `since_token` 续读的事件流，以及 Presentation WebSocket。ICPC Tools 实机联调和完整协议兼容性尚待验收。 [上游对接规范](docs/zjyycoj-upstream-spec.md) · [验收清单](TODO.md)
- **设备与扫码** · 设备通过 WebSocket 上报状态和接收指令。`XCPC1` 签名码用于机位、票据和证书等场景，服务端同时提供 HTTP 时间接口和 UDP 校时服务。
- **客户端分发** · Rust 启动器缓存按内容寻址的分片（CAS），用 SHA-256 校验分片，可从局域网节点下载，失败时回源。下载中心与终端部署需要另外准备客户端产物及发布清单。

## 架构

上游数据先经适配层转换为 Hub 的赛事事件。Hub 通过赛事、队伍和座位关联判题数据与现场任务。榜单和角色视图共享这份赛事数据，设备状态与控制指令走独立的 WebSocket 通道。

```mermaid
flowchart TB
    OJ["上游 OJ / NDJSON 回放"] -->|适配与入库| HUB["Go 核心服务<br/>赛务 API · CDS · 事件总线 · 设备协同"]
    HUB -->|持久化业务数据与事件| DB[(SQLite)]
    HUB <-->|HTTP / WebSocket| WEB["Vue Web · 门户 / 工作台 / 大屏"]
    HUB -->|CLICS / Presentation| TOOLS["ICPC Tools · 待实机联调"]
    HUB <-->|控制 / 校时 / 分片分发| EDGE["考试端 · 打印端 · 启动器"]
```

| 模块 | 职责 |
| --- | --- |
| **Go 服务** | 在单一进程中提供 Contest Data Server（CDS）、赛务 REST API、设备控制通道、HLS 转发与校时服务。SQLite 保存赛务主数据与事件，二进制内嵌构建后的 Web 静态资源。 [server/](server/) |
| **Web** | Vue 3、TypeScript、Vite 与 Naive UI 构建的单页应用，包含公众门户、控制台、移动工作台和两类大屏。 [web/](web/) · [产品设计](docs/report/README.md) |
| **考试端** | Electron 与 Vue 应用包含签到流程、本地配置缓存、浏览器策略和边缘录屏模块。Rust 探针与守护服务单独构建，Windows 管控与录屏需要目标环境联调。 [clients/exam-client/](clients/exam-client/) |
| **打印端** | Python（PySide6 界面）客户端，提供 ESC/POS 小票预览和打印、代码打印任务及本地队列。 [clients/balloon-printer/](clients/balloon-printer/) |
| **统一启动器** | Rust 命令行程序负责校时、拉取清单、缓存分片和启动对应角色的客户端。 [clients/launcher/](clients/launcher/) |

服务端以单实例方式部署，默认使用 SQLite。 [架构决策](docs/architecture-decisions.md) · [接口与权限规范](docs/report/18-旧版兼容清理与接口规范.md)

## Docker 一键部署

在已安装 Docker Engine 和 Compose 插件的 Linux 服务器上下载安装脚本并执行。 [安装脚本](deploy/install.sh)

```sh
curl -fSLo xcpc-install.sh https://raw.githubusercontent.com/pananniyanjie/xcpc-hub/main/deploy/install.sh &&
  sh xcpc-install.sh
```

默认安装到 `~/xcpc-hub`，也可以通过 `sh xcpc-install.sh /path/to/xcpc-hub` 指定目录。数据保存在安装目录的 `data/` 中。打开 `http://服务器IP:8080/login`，使用 `admin` 和 `.env` 中的 `XCPC_ADMIN_PASS` 登录。

脚本并行检测 `ghcr.io`、`ghcr.1ms.run`、`ghcr.nju.edu.cn` 和 `ghcr.m.daocloud.io`。通过发布摘要校验的源按镜像层下载耗时排序，抽样不可用时参考镜像清单响应时间，拉取失败后自动尝试下一源。DaoCloud 的 GHCR 加速服务采用镜像白名单。 [DaoCloud 白名单说明](https://github.com/DaoCloud/public-image-mirror/issues/2328)

重复执行脚本会复用原配置、凭据和数据。已有的手动 Compose 部署继续使用原项目名和数据挂载。

## 快速开始

在仓库根目录开始。构建需要 Go 1.22、Node.js 22 和 `pnpm@12.9.1`。如需安装指定的 pnpm 版本，运行 `npm install --global pnpm@12.9.1`。下列启动命令将 HTTP 与 NTP 绑定到本机回环地址。

### Linux / macOS（Bash 与 GNU Make）

```bash
make build-single-binary

export XCPC_HTTP_ADDR=127.0.0.1:8080
export XCPC_NTP_ADDR=127.0.0.1:1123
read -r -s -p '设置本地试用管理员密码 ' XCPC_ADMIN_PASS
printf '\n'
export XCPC_ADMIN_PASS
if [ -n "$XCPC_ADMIN_PASS" ]; then
  ./bin/xcpc-hub
fi
```

### Windows（PowerShell 7.2+）

```powershell
Push-Location web
pnpm install --frozen-lockfile
pnpm build
Pop-Location

Push-Location server
$env:CGO_ENABLED = '0'
go build -o ../bin/xcpc-hub.exe ./cmd/xcpc-hub
Pop-Location

$env:XCPC_HTTP_ADDR = '127.0.0.1:8080'
$env:XCPC_NTP_ADDR = '127.0.0.1:1123'
$env:XCPC_ADMIN_PASS = Read-Host '设置本地试用管理员密码' -MaskInput
if ($env:XCPC_ADMIN_PASS) {
    .\bin\xcpc-hub.exe
}
```

打开 `http://127.0.0.1:8080/` 查看公众门户。全新数据库可用 `admin` 和刚输入的密码在 `/login` 登录，进入控制台创建测试赛事、导入队伍并排座。`XCPC_ADMIN_PASS` 仅在首次初始化账号时生效。需要演示账号时，以 `--demo` 启动或设置 `XCPC_ENABLE_DEMO_ACCOUNTS=1`。

| 入口 | 路径 |
| --- | --- |
| 公众门户 · 寻座、榜单、报名、证书核验、竞赛档案 | `/` · `/seat` · `/board` · `/register` · `/verify` · `/archive/{简称}` |
| 控制台 · 赛中运行、赛前准备、赛后、系统 | `/console` |
| 移动工作台 · 派送、拍摄、我的机房、教练 | `/m` |
| 大屏 · 赛场大屏、指挥大屏（首次打开显示 6 位配对码） | `/screen/venue` · `/screen/command` |
| 客户端下载 | `/downloads` |
| API · CLICS 根端点、交互文档、OpenAPI 3.1 | `/api` · `/api/docs` · `/api/openapi.json` |

受保护的 API 支持 Bearer Token 或 Basic Auth。每个接口所需的权限码由服务端路由表自动写入 `/api/openapi.json`；权限与 12 个预置角色的对应关系见 [角色与权限模型](docs/report/02-用户角色与权限模型.md)。

<details>
<summary>数据目录、端口与容器构建</summary>

| 环境变量 | 程序默认值 | 用途 |
| --- | --- | --- |
| `XCPC_HTTP_ADDR` | `:8080` | Web、API 和 WebSocket 的 TCP 监听地址 |
| `XCPC_NTP_ADDR` | `:1123` | 内置 NTP 的 UDP 监听地址 |
| `XCPC_DB_DSN` | `./data/xcpc_hub.db` | SQLite 数据库路径 |
| `XCPC_DATA_DIR` | `./data` | 媒体、物料及分片等运行数据目录 |
| `XCPC_ADMIN_USER` | `admin` | 首次初始化的管理员用户名 |

也可从仓库根目录运行 `docker build -f deploy/Dockerfile -t xcpc-hub:local .`。Compose 文件提供数据卷和端口映射模板。试用前请按隔离环境配置监听范围和初始化凭据。 [Dockerfile](deploy/Dockerfile) · [Compose 模板](deploy/docker-compose.yml)

</details>

## 开发与贡献

- 前端开发时先启动 Go 服务，再在 `web/` 下运行 `pnpm dev`。Vite 开发服务器通过代理访问本机 `8080` 上的后端。 [Vite 配置](web/vite.config.ts)
- 常用验证入口包括 `web/` 下的 `pnpm build`、`server/` 下的 `go test ./...`，以及打印端目录下的 `python -m unittest discover -s tests -v`。 [Makefile](Makefile)
- 打印机、ICPC Tools 和 Windows 守护服务的实机联调另行验收。 [验收清单](TODO.md) · [验收报告](docs/report/17-验收报告.md)
- 提交 Issue 或 PR 时请附上涉及的角色、上游赛事源、终端环境和脱敏日志。涉及封榜、断线恢复或设备控制的改动，请同时说明复验场景。

## 许可

`xcpc-hub` 项目代码采用 **GNU Affero General Public License v3.0**，限第 3 版，SPDX 标识为 `AGPL-3.0-only`。 [许可证全文](LICENSE)

- 分发受本许可约束的修改版或衍生作品时，须按第 5 条以相同许可授权该作品。分发受本许可约束的可执行文件或容器镜像时，须按第 6 条提供对应源代码。
- 用户通过网络与修改版交互时，须按第 13 条显著向这些用户提供免费获取该运行版本对应源代码的方式。

独立应用仅通过公开 API 对接时，通常可采用自身的许可证。第三方依赖与外部工具适用各自的许可证。
