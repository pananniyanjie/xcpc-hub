# Wave 4 指挥大屏与单二进制构建评审记录

记录日期为 2026-11-30。对应 TODO 中的高危告警自动聚焦、指挥大屏轮播控制验收，以及前端产物与 Go embed 构建链路。[实施 TODO](../TODO.md)

## 告警数据流

```mermaid
flowchart LR
    Exam[考试端监考事件] --> Alerts[(SQLite proctor_alerts)]
    Handle[监考工作台处置] --> Alerts
    Alerts --> Overview[指挥中心聚合接口]
    Overview --> Focus[按当前赛事计算高危聚焦]
    Control[现场按钮和远控 WebSocket] --> Selection[轮播位置与显式定格]
    Focus --> Screen[指挥大屏]
    Selection --> Screen
```

- `GET /api/v1/command-center/{cid}` 在同一次 SQLite 查询中计算该赛事的全部 `OPEN` 告警及其中 `CRITICAL` 的数量。查询失败时返回 HTTP 500，避免大屏把读数失败解释成告警清零。[聚合处理器](../server/internal/api/server_api.go)
- `/screen/command` 每 4 秒独立获取聚合数据，队伍名称和告警明细各自回填。聚合请求异常或超过一个轮询周期时，大屏在页首提示刷新中断，并继续使用本赛事上次有效快照及其聚焦状态。赛事切换和页面卸载会取消旧请求。[大屏组件](../web/src/modules/screen/CommandScreenView.vue)
- 当前赛事切换时，大屏从竞赛口重新开始，共享控制客户端立即发送包含新赛事 ID 的 `TELEMETRY`。大屏仅接受三个已有口作为 `LOCK_DOMAIN` 的目标，且对明确指向其他赛事的 `CONTEST` 指令跳过状态更新。[控制客户端](../web/src/shared/controlWs.ts)

## 定格优先级

自动聚焦由当前有效快照派生，人工定格和远控定格共用一份显式选择。采用以下交互规则。

| 条件 | 画面与状态 |
| --- | --- |
| 没有待处置的高危告警 | 按竞赛口、系统口、监考口轮播。人工按钮和远控均可定格。 |
| 出现一条或多条 `OPEN` 的 `CRITICAL` 告警 | 自动切到监考口并暂停轮播，顶部显示待处置数量。三口切换和普通定格按钮停用，横幅提供处置后继续定格监考口的按钮。 |
| 聚焦期间收到远控命令 | `LOCK_DOMAIN` 更新处置后的定格目标，`UNLOCK_ROTATION` 清除显式定格。屏幕继续显示监考口。 |
| 最新有效快照中高危待处置数量为零 | 恢复保存的选择。存在显式定格时应用定格，否则从该口开始一个完整的停留周期。 |

正常刷新时，数据库状态变化在下一次轮询响应后生效。页面切换沿用现有过渡动画。实际赛事网络和长时间后台运行下的时延留待现场测量。

## 构建边界

- `make build-single-binary` 和 `make server` 都先执行 `pnpm install --frozen-lockfile` 与 `pnpm build`。Vite 直接生成 `server/cmd/xcpc-hub/webdist`，Go 随后通过 `//go:embed` 将其编入单二进制。GNU Make 并行执行时也沿用此依赖顺序。[Makefile](../Makefile) · [Vite 配置](../web/vite.config.ts) · [Go 入口](../server/cmd/xcpc-hub/main.go)
- `webdist` 随源码提交，可直接运行 Go 测试。Windows 干净检出曾因 CRLF 转换生成不同的 Vue/CSS 指纹文件。`.gitattributes` 固定前端源码及嵌入资源的文本换行为 LF，复验后构建输出与 Git 索引中的文件逐一匹配。[Git 属性](../.gitattributes)
- Docker 的前端阶段从 `package.json` 读取确切 pnpm 版本并按锁文件构建。`.dockerignore` 排除本地 `node_modules` 和 `webdist`，服务端阶段只从前端构建阶段接收资源目录。本地随 Node 安装的 Corepack 0.30.0 实测出现注册表签名校验错误，因此镜像内通过 npm 安装指定的包管理器版本。[Dockerfile](../deploy/Dockerfile) · [Docker 构建上下文](../.dockerignore) · [前端包配置](../web/package.json)

## 验收记录

环境为 Windows amd64、Go 1.22.0、Node.js 22.13.0、pnpm 12.9.1、GNU Make 4.2.1 和 Chrome 无头模式。验收使用独立的 SQLite 数据库和两个临时赛事。

| 检查 | 实际结果 |
| --- | --- |
| `CGO_ENABLED=0` 下运行 `go test -count=1 ./...` | 通过。新增回归用例验证按赛事、级别和状态聚合，依次关闭两条高危告警，并验证读取失败返回 HTTP 500。 |
| `pnpm install --frozen-lockfile`、`pnpm typecheck`、`pnpm build` | 通过。新构建同时刷新了提交的 `webdist`。 |
| 从未带 `webdist` 或 `node_modules` 的 Git 检出副本运行 `mingw32-make.exe -j4 build-single-binary` | 通过。34 个生成文件的 SHA-256 与 Git 索引一致。启动生成的 Go 二进制后，11 条 SPA 路由返回同一入口 HTML，33 个 JS/CSS 静态资源的类型和字节均匹配磁盘文件。 |
| 真实浏览器、Go HTTP 和 WebSocket 联调 | 通过。覆盖三口轮播、人工定格、`HIGH` 不触发、明细失败时高危仍生效、两条告警只关闭一条继续聚焦、聚合刷新中断后恢复、远控定格和解锁、无效目标、横幅保留监考口，以及切换赛事时取消旧请求并接收新赛事命令。两次样例从发送高危事件到监考口渲染分别用时 3.66 秒和 3.57 秒。 |

相关回归测试可从 `server` 目录运行 `go test ./internal/api -run TestCommandCenterProctorAlertCounts -count=1`。[告警聚合回归测试](../server/internal/api/command_center_test.go)

### 复验步骤

1. 在干净副本中生成单二进制并用临时数据库运行。建立两个赛事，在浏览器中打开 `/screen/command` 并选中其中一场。将停留时间设为 8 秒，观察三口顺序切换，再定格到竞赛口或系统口。
2. 连接 `/api/v1/control/ws`，以当前赛事的 `exam` 客户端发送 `HELLO`。发送一条 `HIGH` 级别的 `EVENT`，再发送两条标题不同、`alert_type` 为 `BLOCK_PROCESS`、`severity` 为 `CRITICAL` 的 `EVENT`。观察当前计数与监考口的显示。
3. 用监考工作台或 `POST /api/v1/contests/{cid}/proctor/alerts/{id}/status` 依次处置两条记录，状态可设为 `DISMISSED`。关闭最后一条前，可在浏览器阻断聚合请求，再解除阻断，观察刷新提示和定格恢复。
4. 通过 `POST /api/v1/devices/command` 以 `CONTEST` 范围向选中赛事下发 `LOCK_DOMAIN` 和 `UNLOCK_ROTATION`。`LOCK_DOMAIN` 的 `payload.domain` 可取 `contest`、`system` 或 `proctor`。聚焦时下发命令，处置最后一条后检查相应画面。再切换到第二场，验证旧告警清理和新赛事远控。

## 待验收

- Docker 镜像的实际构建和运行、现场赛事全流程和 Windows 客户端联调仍待执行。本地环境验证了指定 pnpm 版本可安装，Docker 运行环境待补齐。
- 指挥大屏各业务字段逐项对照、赛事高峰期间的聚合响应时延以及现场 HTTPS 下的控制链路仍待联调。
