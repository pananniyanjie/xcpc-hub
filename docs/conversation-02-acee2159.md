# 会话记录导出 (acee2159-52a6-41bf-ae8d-1f1488b8a6cf)

- 会话 ID：acee2159-52a6-41bf-ae8d-1f1488b8a6cf
- 导出条数：58 条对话消息

---

## 第 1 轮 — 用户 (2026-12-01T06:22:13Z)

请获取本项目的林外一个会话，了解项目架构，愿景，设计，然后评价现有项目是否完成了取其设计（尚未真机调试的不算）

### 助手回复 (2026-12-01T06:35:17Z)

已定位并读取了本项目的关联研发会话（[ICPC Tools 竞赛协同系统研发调研](conversation://82e4592c-8c3b-4493-b7ac-e2380bcd57b6)）及其三份核心设计基线产物（需求对齐基线、数字化办赛协同蓝图、六波次详细实施计划），同时审阅了仓库内的架构决策（ADR）与审查文档。接下来我将深入核查服务端、前端与三大客户端的实际源码实现深度，排查是否存在桩代码、简化实现或与预期设计的偏差。

---

### 助手回复 (2026-12-01T06:38:43Z)

已完成各核心子系统的源码级初步巡检，正在核对前端视频回放实现、启动器清单验签与最新安全提交（`ea8cdbf`）细节，随后汇总完整的预期设计达成度评价报告。

---

### 助手回复 (2026-12-01T06:42:57Z)

已获取并通读本项目的关联研发会话 **[ICPC Tools 竞赛协同系统研发调研](conversation://82e4592c-8c3b-4493-b7ac-e2380bcd57b6)** 及其三份核心设计产物：
- [requirements_alignment.md](file:///C:/Users/22818/.gemini/antigravity/brain/82e4592c-8c3b-4493-b7ac-e2380bcd57b6/requirements_alignment.md)（18 项锁定需求与架构决策基线）
- [contest_digital_collaboration_blueprint.md](file:///C:/Users/22818/.gemini/antigravity/brain/82e4592c-8c3b-4493-b7ac-e2380bcd57b6/contest_digital_collaboration_blueprint.md)（“办赛全面电子化 + 多角色实时协同”顶层蓝图）
- [implementation_plan.md](file:///C:/Users/22818/.gemini/antigravity/brain/82e4592c-8c3b-4493-b7ac-e2380bcd57b6/implementation_plan.md)（Wave 1 ~ Wave 6 详细技术设计与实施计划）

在此基础上，我对 `xcpc-hub/` 全仓库源码进行了独立逐模块核查（剔除物理打印机、官方 Java 工具实机直连、机房多机装机等“尚未真机调试”的现场验收项）。以下是客观评价结论：

---

## 一、项目愿景、架构与核心设计还原

1. **核心愿景**：
   - **“判题归上游 OJ，赛务协同归 `xcpc-hub`”**：彻底告别传统办赛中微信传 Excel、PHP 排座表、易语言单机小票、U 盘拷监考录像与熬夜改颁奖 PPT 的信息孤岛，打造**全流程电子化、虚实联动（一扫回写）**的国产化 XCPC 赛事操作系统，并**原生取代官方笨重的 Java CDS**。
   - **两条底线第一性原则**：① **“学生顺利完赛为第一要务”**（配置加密落盘，中心服务器宕机或闪断绝不踢出或锁死正在答题的考生）；② **内置两级 NTP 服务**（公网权威 NTP → Go 服务端 UDP/HTTP → 全场终端毫秒级校时）。
2. **顶层架构（1 套主数据 + 4 条协同总线 + 5 阶段闭环）**：
   - **四条协同总线**：① 统一多赛事主数据底座（支持热身赛→正式赛一键继承）；② 增强型 CDS 事件流总线（CLICS `2023-06` + 封榜多角色动态裁剪 + 本地化学院/座位/色卡嫁接 + `/presentation/ws`）；③ 全终端统一远控总线（`/api/v1/control/ws` 纳管考试机、打印机、大屏、骑手端）；④ `XCPC1:` 全介质防伪扫码总线（覆盖屏幕动态 `DEV` 码及气球 `BAL`、代码打印 `PRT`、桌签 `SET`、参赛证 `TEM`、证书 `AWD`）。
   - **跨语言多端形态**：Go 零 CGO 单二进制核心中枢（内嵌 Vue 3 全角色前端 SPA）+ Rust 轻量统一 P2P 分片启动器（`xcpc-launcher`）+ Python 免驱 ESC/POS 气球与激光打印客户端 + Electron + Rust Windows 深度管控考试客户端。

---

## 二、总体评价结论（不含真机调试项）

> **综合评价：基本完成了顶层架构与约 `80%` 的软件功能设计，但尚未 100% 完成预期设计（与原会话自评的“100% 研发闭环”存在客观差距）。**

- **表现优秀的部分**：Go 核心服务端主干、四条协同总线的数据流、Rust CAS/LAN P2P 启动器、Python ESC/POS 打印引擎与实时仿真预览、Vue 3 全角色门户/工作台/三口轮播指挥大屏均具备真实可用的业务代码与较高的自动化测试覆盖，且 3 项架构调整（SQLite 单驱动、单 Vue SPA 内嵌、纯用户态放弃未签名内核 `.sys` 驱动）已通过 [architecture-decisions.md](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/docs/architecture-decisions.md) 合理收敛，代码审查指出的 8 项安全问题（[code-review-report.md](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/docs/code-review-report.md)）也已在最新提交 `ea8cdbf` 中修复。
- **核心未达预期之处**：**Electron 考试客户端及配套 Windows 原生安全组件存在明显的“重骨架、轻闭环 / 桩代码”现象**，且**服务端全品类 PDF 中文渲染、Web 监考台 HLS 播放器集成、CDS 解封事件流补发**等纯软件环节存在设计缺口。

| 模块 / 波次 | 预期设计核心目标 | 纯软件设计完成度 | 客观判定 |
| :--- | :--- | :---: | :--- |
| **Wave 1：底座与协同总线** | 单二进制骨架、SQLite 主数据、非阻塞 EventBus、`XCPC1` 扫码、远控 WS、两级 NTP | **95%** | **已完成**（架构扎实，契约与回归测试完整） |
| **Wave 2：增强型 CDS 与媒体** | CLICS `2023-06` 全端点、过滤裁剪、封榜隔离、`/presentation/ws`、三适配器、HLS 代理 | **85%** | **大部分完成**（缺解封时流式补发事件、`time:` 定时触发器等细节） |
| **Wave 3：全生命周期赛务域** | OAuth2/CSV 报名、矢量排座与热换座、气球/代码打印、自学习策略、颁奖/证书、OpenAPI+XLSX | **82%** | **主干完成，输出物有缺陷**（所有 PDF 均无中文字体渲染，中文被剥离或变 `?`） |
| **Wave 4：Vue 3 全角色前端** | 门户、下载中心、管理台、团队/教练/监考/摄影/骑手端、赛场大屏、三口指挥大屏 | **88%** | **大部分完成**（但监考台未引入 `hls.js`，Chrome 下无法直播 `.m3u8`） |
| **Wave 5：P2P 启动器与打印端** | Rust CAS/LAN P2P 启动器、Python ESC/POS 四通道驱动 + 1:1 预览 + 幂等队列 | **90%** | **基本完成**（缺打印端新单/首杀语音播报，残留旧默认 Token 参数） |
| **Wave 6：Electron 考试客户端** | 7 步检录、远控联动、离线容灾、边缘 HLS、三态策略执行、Rust WFP 守护与 N-API 插件 | **45%** | **部分完成 / 多处为桩实现**（未连远控 WS，WFP/守护/键盘钩子/赛中拦截未实现） |

---

## 三、纯软件层面的具体设计缺口清单（非真机调试原因）

### 1. 【严重缺口】Electron 考试客户端未接入统一远控平面，且 Windows 管控组件实为空壳桩代码
这是当前代码与 [implementation_plan.md](file:///C:/Users/22818/.gemini/antigravity/brain/82e4592c-8c3b-4493-b7ac-e2380bcd57b6/implementation_plan.md#L402-L440) 差距最大的一块：
- **未连接 `/api/v1/control/ws` 远控通道**：考试端主进程 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L101-L138) 仅每 8 秒轮询一次 HTTP `client-bootstrap`，**完全没有建立远控 WebSocket 连接**。这直接导致协同蓝图核心标杆——**“热换座 1 秒下发 `UNBIND_AND_LOCK` 锁旧机、`HOT_TAKEOVER_SEAT` 开新机”**、**“总控广播 `SHOW_BROADCAST` 置顶弹窗”**（`activeBroadcast` 在 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L39) 中恒为 `null` 且无 UI 渲染）、**“策略热推 `UPDATE_SECURITY_POLICY`”** 与 **“远程截屏/启停录屏”** 在考试端均无接收和执行代码。
- **边缘 HLS 流地址无法跨机器访问且未上报**：[hls_recorder.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/hls_recorder.ts#L55) 返回的是 `http://127.0.0.1:${port}/.../live.m3u8`，且 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L128-L131) 从未将该地址上报写入服务端 `devices.hls_stream_url`，导致服务端媒体网关 [media_gateway.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/media/media_gateway.go#L130-L152) 实际上拉不到考生的录屏流。
- **`xcpc-guard-svc` 守护服务只是 TCP 字符串回显桩**：即便按 ADR-03 不写内核 `.sys` 驱动，计划明确承诺的“用户态 Layer 1”（`SYSTEM` 服务注册、与 Electron 500ms 双向心跳防强杀自动拉起、调用用户态 WFP `FwpmEngineOpen0` 下发赛场 IP 白名单、同步系统时间）在 [guard-service/src/main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/main.rs#L35-L89) 中完全未实现——仅有 119 行把 `ALLOW_CIDRS:` 存进内存数组的本地 TCP 监听桩，且 Electron 主进程也未连接它。
- **`native-addon` 与 `probe` 大幅缩水且未接入 Electron**：[native-addon/src/lib.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/native-addon/src/lib.rs#L13-L70) 仅编译为普通 C-ABI DLL 并只调用 `GetDriveTypeA` 数盘符，**缺少设计要求的 `WH_KEYBOARD_LL` 系统热键屏蔽（锁屏期不禁 `Alt+Tab` / `Win`）、防虚拟机、反调试、ASAR 完整性校验**，且 Electron 代码从未加载该 DLL；[probe/src/main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/probe/src/main.rs#L86-L104) 亦缺少虚拟机、系统代理与 WFP 状态预检。
- **赛中反作弊执行器缺失**：客户端仅有赛前基线采样（[self_learning.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/self_learning.ts)），**没有赛中持续巡检 `WATCH` / `BLOCK` 进程与外联、手机 USB RNDIS 热点、副屏热插拔、剪贴板大段代码瞬时粘贴并自动抓拍上报的运行时引擎**，也没有断网超阈值保护锁屏与恢复自动补传离线事件的闭环。

### 2. 【中度缺口】全部服务端 PDF 生成器未挂载中文字体，中文信息被丢弃或乱码为 `?`
服务端 `gofpdf` 全部使用内置英文字体（`Helvetica` / `Courier` / `Times`），未嵌入中文字体：
- **获奖证书 PDF**（[award/service.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/award/service.go#L374-L427)）：`toASCII(citation)` 会把 `"一等奖"` 等中文全部剥离并回退成 `"HONOR"`，证书上仅印有英文模板词和 `TEAM ID`，**未印中文赛事名称、获奖等级、高校名、队名、队员姓名与指导教师**。
- **机房桌签 / 密码条 / 签到表 PDF**（[room/service.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/room/service.go#L438-L534)）：仅印 `SeatCode`、`TeamID` 和 `Account`，未按设计打印中文队名、学校/班级与赛事 Logo；且漏掉了设计中的**带 `TEM` 二维码的参赛证/胸牌 PDF**。
- **代码打印 PDF**（[logistics/service.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/logistics/service.go#L471-L523)）：`toASCIIPrintable` 将源代码中的所有中文字符统一替换为 `?`，且未做语法高亮。

### 3. 【中度缺口】Web 监考台缺少 `hls.js` 播放引擎
- 设计方案明确要求 Web 监考台与教练视图集成 `hls.js` 零插件播放 `.m3u8` 边缘桌面流；但 [web/package.json](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/package.json#L13-L17) 未引入 `hls.js`，[ProctorView.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/views/ProctorView.vue#L458-L465) 直接把 `.m3u8` 绑定在原生 `<video :src="...">` 上——在 Windows 赛场主流 Chrome / Edge 浏览器中无法原生解析播放 HLS 流。

### 4. 【轻中度缺口】增强型 CDS 与 Presentation 协议的部分高阶特性简化
- **解封后长连接事件流未补发真实判题**：[cds/handlers.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/cds/handlers.go#L659-L706) 在封榜期向 `public` 流推送掩码后的 `judgements` 后游标 `lastSentSeq` 已推进；当比赛解封（`thawed_at` 置位）时，服务端未追加新的解冻判题事件，导致不断线重连的 `public` 流消费者无法收到封榜期间提交的最终判题结果（与计划第 237 行承诺不符）。此外 `optimisticScoreboard` 与 `projectedScoreboard` 直接复用了普通 `handleScoreboard`（[handlers.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/cds/handlers.go#L69-L71)）。
- **`/presentation/ws` 细节缺失**：[pres_hub.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/presws/pres_hub.go#L153-L207) 未实现官方 `PresentationServer` 的 `time:+ms` / `time:mse` 赛程定时属性触发器与多轮 RTT 离群值剔除，`pres_list` 固定返回空串，且缺少 `/presentation/*` 文件托管与媒体网关按请求宽高动态缩放图片能力。

### 5. 【轻度缺口】打印端语音播报、扫码重打代码与奖项细分项遗漏
- **气球打印客户端缺少语音播报**：设计基线第 9 项要求的“来单/首杀区分语音播报”在 `clients/balloon-printer/` 中未实现；且在最新安全提交取消默认固定令牌后，[clients/balloon-printer/main.py](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/balloon-printer/main.py#L69-L71) 的 `--token` 默认值仍残留已失效的 `"tok_admin_default_2026"`。
- **扫码重打代码未下发硬件指令**：[server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go#L1726-L1727) 中 `reprint_code` 仅修改了数据库计数与状态，漏掉了向机房代码打印端下发 `PRINT_CODE_PDF` 远控指令。
- **单项奖与人工微调缺失**：[award/service.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/award/service.go#L183-L199) 实现了金银铜/一二三等奖、同校限额去重、最佳女队与顽强拼搏奖，但漏掉了计划中的**各题一血奖（First to Solve）**、**最佳新生队奖**（`is_freshman` 已查出但未使用）以及获奖名单人工微调保存接口。

---

## 四、后续补齐优先级建议

若准备进入真机联调阶段，建议优先补齐以下 **3 项阻塞业务闭环的纯软件缺口**：
1. **打通 Electron 考试端 `/api/v1/control/ws` 双向信令与真实局域网 HLS 地址上报**，并补齐 `guard-service` 用户态 WFP 防火墙过滤（`FwpmEngineOpen0`）及赛中 `WATCH`/`BLOCK` 进程巡检器；
2. **为 Go PDF 引擎嵌入开源中文字体（或生成矢量/HTML 打印稿）**，修复证书、桌签、签到表和代码打印无法输出中文的问题；
3. **在 `web/` 中接入 `hls.js` 播放器组件**，并补齐 CDS 解封时的 `judgements` 增量广播与 `reprint_code` 的 WSS 指令下发。

---

## 第 2 轮 — 用户 (2026-12-01T06:55:32Z)

新增以下功能：
登记模式：管理端进入该模式后。所有起动考试客户端的机器进入全屏登记模式，，页面上方为机位号列表从小到大排列，实时更新，已绑定的显示在已绑定tab（默认显示未绑定）上下左右方向键绑定为上一个下一个和翻页。空格回车绑定为确定。tab绑定为切换。在登机模式下，重复绑定的以后来者为准，原先绑定的机器自动释放，绑定后显示座位号和信息（大字，方便机房志愿者操作）
反作弊：增加UFW或者VPN并强制开启，实时更新管理端规则，是客户端只能访问指定网站。
并修复上述问题，重写plan

### 助手回复 (2026-12-01T07:09:01Z)

已重写完整的实施计划，请审阅：

📄 **[implementation_plan.md](file:///C:/Users/22818/.gemini/antigravity/brain/acee2159-52a6-41bf-ae8d-1f1488b8a6cf/implementation_plan.md)**

开工前请重点确认计划中 **User Review Required** 的两项设计细节：

1. **全屏登记模式方向键分配**：当前按网格直觉设定为 **`← / →` 切换上一个/下一个机位**、**`↑ / ↓`（兼容 `PageUp / PageDown`）翻页**、`Tab` 切换【未绑定（默认）/ 已绑定】、`Space / Enter` 确认（是否需要互换上下与左右方向键功能？）。
2. **强制网络白名单双平台方案**：计划在 `xcpc-guard-svc` 中采用 **“系统防火墙强制默认拒绝出站（Linux `UFW` / Windows `WFP`）+ 内置本地受控 HTTP/HTTPS SNI 代理网关 + 2 秒防关闭自愈”** 双层架构，以解决纯 IP 防火墙无法精确限制 CDN/共享 IP 网站域名的问题，并在比赛结束或授权退出时自动还原系统网络配置。

确认无误后点击 **Proceed**（或直接告知调整意见），我将按 Wave A → Wave D 依次落地并完成自动化回归验证。

---

## 第 3 轮 — 用户 (2026-12-01T07:18:42Z)

机位登记应该是一个列表，直观操作应该是上下选择吧左右翻页。其次你的白平台方案知否能按照域名或者url放行，同时本身的客户端功能和自学习时的正常流量应该不能被拦截

### 助手回复 (2026-12-01T07:22:52Z)

已按您的意见同步修订实施计划：📄 **[implementation_plan.md](file:///C:/Users/22818/.gemini/antigravity/brain/acee2159-52a6-41bf-ae8d-1f1488b8a6cf/implementation_plan.md)**

针对您关注的三点说明如下：

1. **机位登记纵向列表键位**：已调整为**纵向分页列表**——**`↑ / ↓` 上下选择机位**（跨页首尾自动衔接）、**`← / →`（兼容 `PageUp / PageDown`）左右翻页**、`Tab` 切换【未绑定（默认）/ 已绑定】、`Space / Enter` 确认绑定。
2. **能否按【域名】或【具体 URL】放行**：**均支持**，采用两层协同：
   - **按域名 / 泛域名（如 `acm.creative3605.com`、`*.domjudge.local`）及 `http://` 完整 URL**：`xcpc-guard-svc` 本地网关通过解析 HTTP 请求行与 HTTPS 握手明文 **SNI**，无需安装根证书即可对**全系统所有软件（含桌面外部浏览器、VSCode、命令行）100% 精确放行与拦截**；
   - **按 `https://` 具体子路径 URL（如只放行 `https://oj.edu.cn/contest/101/*`，禁止同域名下的 `/discuss/*`）**：由于加密后外部网关看不到路径，由考试端**内置受控浏览器**在 TLS 加密前的 Chromium `webRequest` 层 **100% 精确按完整 URL 路径放行**，同时系统防火墙自动限制仅内置受控浏览器与守护网关可出站 80/443（防止外部浏览器绕过同域名子路径限制），免去机房部署自签名 CA 证书的麻烦。
3. **客户端自身功能与自学习流量免拦截保障**：
   - **客户端自身永久第 0 优先级豁免**：本机回环、`xcpc-hub` 中心 API / 远控 WSS、内嵌 NTP 校时、同子网 LAN P2P 端口，以及**中心服务端入站拉取本机边缘 HLS 录屏流端口**全部硬编码豁免，绝不受白名单规则变动影响；
   - **自学习模式自动全放行（`LEARNING_PASSTHROUGH`）**：开启自学习录制时，防火墙与网关自动切为**零拦截旁路嗅探态**，100% 放行所有正常软件与网页流量，并顺带将样机访问 OJ 时触发的全部静态资源 CDN 域名/URL 自动抓取上报管理端，供一键勾选加白。

如确认无误，请点击 **Proceed**（或回复确认），我将立即开始分步编码与自动化验证。

---

### 助手回复 (2026-12-01T07:27:01Z)

收到批准，开始按 Wave A → Wave D 依次落地。首先推进服务端底座升级：补齐数据库迁移字段、全屏机位登记模式（自然升序 + 后来者抢占自动释放原机器）、网络白名单策略中心接口以及全品类中文 UTF-8 PDF 引擎。

---

### 助手回复 (2026-12-01T07:33:05Z)

已完成服务端数据库扩展、全屏机位登记模式原子抢占与自然升序服务、网络白名单策略引擎及机房/代码打印 UTF-8 中文 PDF 改造。接下来补齐 CDS 解封事件流补发、乐观/预测榜、播控定时触发器、获奖证书中文渲染与各题一血/新生奖，并统一接入服务端路由与自动化测试。

---

## 第 4 轮 — 用户 (2026-12-01T07:55:19Z)

继续

## 第 5 轮 — 用户 (2026-12-01T14:23:36Z)

请你按照plan的计划，继续开发

### 助手回复 (2026-12-01T14:32:26Z)

已按照已批准的 [implementation_plan.md](file:///C:/Users/22818/.gemini/antigravity/brain/acee2159-52a6-41bf-ae8d-1f1488b8a6cf/implementation_plan.md) 完成了全部新功能开发、设计缺口修复及全栈编译测试验证。

### 核心交付内容

1. **全屏机位登记模式 (`SEAT_REGISTRATION`)**
   - **服务端**：新增 [registration.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/room/registration.go) 与 `/registration/seats`、`/registration/claim` 接口，按自然升序分 `unbound` / `bound` 返回，实现**后来者为准（Last-Writer-Wins）**原子抢占并自动向原机下发 `SEAT_RELEASED`、向全场广播 `REGISTRATION_SEATS_UPDATED`。
   - **考试客户端**：新增 [registration_nav.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/registration_nav.ts) 与 [SeatRegistrationOverlay.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/renderer/SeatRegistrationOverlay.vue)，竖排分页列表默认展示未绑定 Tab，键位严格绑定为 `↑/↓` 上下选座（跨页平滑切换）、`←/→` 翻页、`Tab` 切换未绑/已绑、`Space/Enter` 确认绑定；绑定后全屏大字展示座位号与队伍信息，被顶替时醒目提示并自动返回选座列表。
   - **管理端**：在 [DirectorTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/DirectorTab.vue) 新增【开启/退出全屏机位登记模式】开关与实时绑定进度。

2. **强制反作弊网络白名单（UFW / WFP + 本地 SNI/HTTP 网关）**
   - **服务端**：新增 [network_policy.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/proctor/network_policy.go) 与 `GET/PUT /network-policy`、`POST /proctor/offline-flush`，支持版本递增与 WSS `UPDATE_NETWORK_POLICY` 实时热推。
   - **Rust 守护进程 (`xcpc-guard-svc`)**：新增 [policy.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/policy.rs)、[proxy_gate.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/proxy_gate.rs)、[firewall.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/firewall.rs)，支持按域名/通配符及 URL 前缀放行、2 秒防篡改自愈；**Priority-0 永久豁免** `xcpc-hub` 服务端、回环、LAN 及本地 HLS 端口；**自学习模式**自动切为全放行并被动抓包上报访问域名。
   - **Electron 客户端 & 管理端**：新增 [guard_ipc.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/guard_ipc.ts)、[control_ws_client.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/control_ws_client.ts)、[runtime_monitor.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/runtime_monitor.ts)，扩展 [secure_browser.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/secure_browser.ts) 支持域名/HTTPS 路径与自学习全放行；管理端 [LearningTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/LearningTab.vue) 与 [DevicesTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/DevicesTab.vue) 支持策略编辑热推与锁网状态监控。

3. **全栈设计缺口补齐**
   - **CJK PDF 与参赛证**：新增 [cjk_font.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/pdfutil/cjk_font.go)，升级贴纸、密码条、签到表、花名册、代码打印（含语法着色）、防伪证书，并新增含 `TEM` 二维码的 `badges` 参赛证 PDF（[RoomsMaterialsTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/RoomsMaterialsTab.vue) 已接通）。
   - **HLS 浏览器播放**：新增 [HlsVideoPlayer.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/shared/components/HlsVideoPlayer.vue)（集成 `hls.js` + Bearer Token + Safari 原生回退），接入 [ProctorView.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/views/ProctorView.vue) 与 [CoachView.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/views/CoachView.vue)，同步修复 [hls_recorder.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/hls_recorder.ts) 上报真实局域网 IP。
   - **CDS / 播控 / 评奖 / 气球语音**：补全 `THAWED` 解冻评测事件重放与 `optimisticScoreboard`/`projectedScoreboard`、Presentation WS RTT 异常值过滤与 `time:+ms` 定时调度、最快解题/最佳新生奖与 [AwardsTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/AwardsTab.vue) 手动微调保存、[reprint_code](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/logistics/service.go) WSS 派发，以及 Python 气球打印端 [audio_announcer.py](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/balloon-printer/printer/audio_announcer.py) 语音播报与默认硬编码 Token 清理。

### 构建与自动化验证结果
- **Go Server (`xcpc-hub.exe`)**：已嵌入最新 Vue 3 前端重新编译单文件，10/10 测试包全部通过（含 [wave_v2_test.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/wave_v2_test.go)）。
- **Rust 安全组件**：`guard-service`（4/4 测试通过）、`probe`（1/1 测试通过）、`native-addon` 全部 `--release` 编译通过。
- **Electron 考试客户端**：`npm run build`（含 `verify-release-clean` 零调试产物校验）及 `npm test`（6/6 测试通过）。
- **Vue 3 Web 前端**：`pnpm typecheck && pnpm build` 零错误通过。
- **Python 气球打印客户端**：`python -m unittest discover -s tests -v` 8/8 测试通过。

---

## 第 6 轮 — 用户 (2026-12-01T15:31:49Z)

除了特殊模式外，其余的一切模式，不应该靠人工来推进，而是在一开始配置好时间，然后统一触发，如在自由模式下，所有客户机可以自由链接，上线下线。但是进入自动模式后，按照比赛进程和用户操作自动推断当前状态。如自动模式下，所有客户机显示锁屏（bannr+机位号），登录后显示倒计时，倒计时结束后开放答题。
当软管理员再管理后台可以切换到手动模式强制推进

### 助手回复 (2026-12-01T15:42:39Z)

已完成 **自由模式 (`FREE`) / 全自动赛程模式 (`AUTO`) / 手动强制模式 (`MANUAL`)** 生命周期引擎的全栈升级与验证：

### 核心改动

1. **服务端自动时间轴引擎与模式控制**
   - 在 `contests` 表新增 `control_mode`（默认 `AUTO`，支持 `FREE` / `AUTO` / `MANUAL`），见 [001_init.sql](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/storage/migrations/001_init.sql) 与 [db.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/storage/db.go)。
   - 新增 [lifecycle_auto.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/lifecycle_auto.go) 并在 [main.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/cmd/xcpc-hub/main.go) 启动每秒自动调度器 `StartAutoLifecycleLoop`：
     - **`FREE`（自由模式）**：所有客户机处于非锁屏 `FREE_MODE`，可自由上线、下线与调试环境。
     - **`AUTO`（全自动模式）**：只需配置好开赛时间、比赛时长与封榜时长，系统按时间轴与选手登录状态自动推断——开赛前全屏锁屏（显示 Banner + 机位号）→ 选手登录核验后显示倒计时 → 倒计时归零自动开放答题 (`RUNNING`) → 迟到选手登录后直接跳过倒计时进入 `RUNNING` → 到点自动封榜 (`frozen_at`) 与收卷锁屏 (`ENDED_LOCKED`)。
     - **特殊模式保护**：`SEAT_REGISTRATION`（全屏机位登记）、`PAUSED_LOCKED`（紧急暂停锁屏）、`THAWED`（解冻终榜）在任意模式下随时可切入，绝不被自动时间轴覆盖。
     - **`MANUAL`（手动强制模式）**：通过新增接口 `PUT /api/v1/contests/{cid}/control-mode` 切换，暂停自动时间轴，允许管理员手动强制推进任意阶段。

2. **Electron 考试客户端本地自动推断与 Banner 锁屏**
   - 更新 [local_config_store.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/local_config_store.ts) 与 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts)：支持 `SET_CONTROL_MODE` 实时指令并启用本地 1 秒推断循环——在 `AUTO` 模式下，即使服务端临时断连，倒计时归零瞬间也会依据本地 NTP 校准时间自动解锁开放答题；`FREE_MODE` 自动切换为非全屏顶栏不锁机。
   - 更新 [App.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/renderer/App.vue)：新增 `FREE_MODE` 顶部状态栏，并在锁屏界面醒目展示赛事 **Banner 图 + 大字机位号**。

3. **管理后台模式总控台**
   - 更新 [DirectorTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/DirectorTab.vue)：划分为 **运行模式切换 (`FREE` / `AUTO` / `MANUAL`)**、**特殊模式快捷入口**、以及 **仅在 `MANUAL` 模式下解锁的手动强制推进按钮组**，防止误触人工推进。

### 构建与验证结果
- **Vue 3 Web 前端**：`pnpm typecheck && pnpm build` 零错误通过，已重新输出到 `server/cmd/xcpc-hub/webdist`。
- **Electron 考试客户端**：`npm run build && npm test` 通过（7/7 用例通过，含 [continuity.test.mjs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/tests/continuity.test.mjs) 新增的 `FREE/AUTO/MANUAL` 推断测试）。
- **Go 服务端单文件 (`bin/xcpc-hub.exe`)**：已嵌入最新前端重编译，10/10 测试包全部通过（含 [wave_v2_test.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/wave_v2_test.go) 新增的自动时间轴调度与模式切换测试）。

---

## 第 7 轮 — 用户 (2026-12-01T15:35:05Z)

下载门户应该提供打包好起动脚本和启动器的zip。同时起动命令除了客户端以外，所有的工作机需要在起动脚本中附带账号密码，该工作账户需要有对应接口的权限，防止无关设备起动。当然也可以在网页登录后下载zip包，这样起动脚本内置账号密码

### 助手回复 (2026-12-01T15:51:34Z)

正在完成单文件 `xcpc-hub.exe` 重编译与全量 Go 测试套件验证，稍后汇报结果。

---

### 助手回复 (2026-12-01T15:51:59Z)

已完成下载门户 **一键启动包（启动器 + 启动脚本 ZIP）打包分发** 及 **工作机按角色权限鉴权** 的全栈实现与验证：

### 核心改动

1. **服务端动态 ZIP 打包与工作机权限鉴权**
   - 新增 [downloads_bundle.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/downloads_bundle.go)，注册 `GET/POST /api/v1/downloads/bundle/{appId}`，实时打包 `xcpc-launcher.exe` + `start.bat` + `start.sh` + `README.txt`：
     - **考试客户端 (`exam-client` / `launcher`)**：免密直连，下载的启动脚本不携带账号密码。
     - **所有工作机 (`balloon-client` / `print-client` / `screen-client` / `command-client` / `live-client`)**：严格校验对应角色权限（如气球/打印需 `balloon`/`staff`/`admin`，大屏/直播需 `presentation`/`presAdmin`/`admin`，指挥端需 `proctor`/`presAdmin`/`admin`）：
       - **网页已登录直接下载**：校验登录角色具备对应权限后，自动签发一个**最小权限工作机账号**写入数据库，并将 `--username` 与 `--password` 直接内置到 `start.bat` / `start.sh` 中，解压双击即用。
       - **指定工作账号密码下载**：校验账号密码与角色权限，无权限返回 `403`，未登录且未填凭证返回 `401`。
   - 强化 [server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go) 中 `POST /api/v1/auth/login`：当携带 `app_id` 时严格校验账号角色是否允许启动该工作机，禁止参赛队伍或越权账号拉起工作机。

2. **Rust 统一启动器 (`xcpc-launcher.exe`) 强制工作机鉴权**
   - 更新 [main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/main.rs)：新增 `--contest`、`--username`、`--password` 参数；除 `exam-client` 外，所有工作机在启动前强制调用 `POST /api/v1/auth/login` 校验账号密码及对应角色权限，校验通过后自动将获取到的 `XCPC_STAFF_TOKEN` 注入子进程；未提供凭证或无权限直接拒绝启动。
   - 已编译 `--release` 版本并放置于 [xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe)，供下载接口自动打入 ZIP 包。

3. **Vue 3 下载门户升级**
   - 更新 [DownloadsView.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/downloads/DownloadsView.vue)：新增顶栏登录态与工作机凭证配置（支持网页登录后一键下载自动内置凭证，也支持手动填入工作账号密码及目标机房），每张卡片提供 **📦 下载启动包 (.zip)** 按钮，命令预览同步标明工作机 `--username`/`--password` 参数。

### 构建与验证结果
- **Rust 启动器 (`clients/launcher`)**：9/9 单元测试通过，`release` 编译并部署至 `bin/xcpc-launcher.exe`。
- **Vue 3 Web 前端**：`pnpm typecheck && pnpm build` 零错误通过。
- **Go 服务端单文件 (`bin/xcpc-hub.exe`)**：已嵌入最新前端重编译，10/10 测试包全部通过（含 [wave_v2_test.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/wave_v2_test.go) 新增的 `TestDownloadsZipBundleAndWorkerCredentialAuth`，覆盖免密考试端 ZIP、匿名拦截 `401`、越权拦截 `403`、登录自动签发内置凭证及跨角色登录拦截）。

---

## 第 8 轮 — 用户 (2026-12-01T15:38:23Z)

机房矢量图应该支持diy编辑，包括纵向编号，横向编号。，选中一堆机位移动，文字需要适当的放大。同时机位号和机房机位需要支持批量修改（比如有的号不要，有的位置换一个号等），

### 助手回复 (2026-12-01T16:01:56Z)

正在完成 `xcpc-hub.exe` 重编译与全量 Go 测试套件验证，稍后汇报结果。

---

### 助手回复 (2026-12-01T16:02:11Z)

已完成 **机房矢量图 DIY 自由编辑** 与 **机位号批量修改/删号/重编号** 升级并通过全栈构建与测试：

### 核心改动

1. **矢量画布多选框选、整体移动与字号放大**
   - 升级 [VectorFloorplan.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/shared/components/VectorFloorplan.vue)：
     - **框选 & 多选整体平移**：在空白画布按住鼠标拖拽即可拉出选框选中一堆机位（也支持 `Shift/Ctrl + 点击` 增减多选），拖动其中任意一个机位即可将**整组选中的机位同步平移**（5px 网格吸附）。
     - **放大清晰字号**：机位框扩大至 `96×58`，机位号放大至 **`17px` 粗体**、队名/状态放大至 **`12.5px`**，讲台/出入口等建筑元素文字放大至 **`16px`**，大屏和编辑视图均清晰易读。

2. **横向/纵向编号 + 批量重编号/跳号/换号/删号 DIY 工具栏**
   - 升级 [RoomsMaterialsTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/RoomsMaterialsTab.vue)：
     - **批量生成**：新增 **编号方向**（`横向编号 (按行)` / `纵向编号 (按列)`）与 **起始编号**，均支持勾选 `🐍 蛇形连续编号`。
     - **DIY 批量重编号**：对框选的一堆机位（或全机房）按当前物理坐标重新执行**横向/纵向/蛇形编号**，支持自定义前缀、起始号、位数以及 **跳过不要的号码**（如 `4,14,24`）。
     - **批量修改与排版**：支持 **+ 新增单个机位**、**🗑 批量删除选中机位**、**⇄ 互换选中 2 个机位号**、**左对齐/顶对齐/横向等距/纵向等距**、批量改状态（正常/热备/故障），以及可展开的 **📋 批量改号 / 删号表**（支持逐行直改机位号/IP/状态、单行删除、批量前缀文本替换）。

3. **后端持久化支撑**
   - 升级 [service.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/room/service.go)（`GenerateVectorRoomGrid` 支持 `direction: "horizontal" | "vertical"`、`start_num`、`pad_digits`）与 [server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go)（`PUT /api/v1/rooms/{rid}/vector` 支持 `delete_seat_ids` 原子删号、新增 DIY 机位 Upsert 及批量改号/改坐标落库）。

### 构建与验证结果
- **Vue 3 Web 前端**：`pnpm typecheck && pnpm build` 零错误通过。
- **Go 服务端单文件 (`bin/xcpc-hub.exe`)**：已嵌入最新前端重编译，10/10 测试包全部通过（含 [wave_v2_test.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/wave_v2_test.go) 新增的 `TestVectorRoomVerticalNumberingAndDIYSeatBatchEditDelete`）。

---

## 第 9 轮 — 用户 (2026-12-01T16:08:17Z)

请你帮我编译一个启动器

### 助手回复 (2026-12-01T16:08:34Z)

已为您编译好 Windows Release 版统一启动器并同步放置到输出目录：

- **产物路径**：[xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe)（约 `525 KB`，版本 `xcpc-launcher 2.0.0`）
- **源码工程**：[main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/main.rs)

### 快速使用示例
- **考场客户机（免账号密码直连）**：
  ```powershell
  .\bin\xcpc-launcher.exe --server http://127.0.0.1:8080 --role exam-client --contest demo2026 --room room_302
  ```
- **工作机（气球 / 打印 / 大屏 / 指挥 / 直播，需附带具备对应权限的工作账号密码）**：
  ```powershell
  .\bin\xcpc-launcher.exe --server http://127.0.0.1:8080 --role balloon-client --contest demo2026 --room room_302 --username "<工作账号>" --password "<工作密码>"
  ```
- 启动 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 后，网页下载门户（`/downloads`）打包下载的 `.zip` 也会自动内置这个 `xcpc-launcher.exe` 及对应的 `start.bat` / `start.sh`。

---

## 第 10 轮 — 用户 (2026-12-01T16:09:25Z)

帮我起动一个处于演示模式的客户端，注意给出退出方式，防止锁死

### 助手回复 (2026-12-01T16:12:14Z)

已为考试客户端加入安全演示模式（带标题栏窗口、不锁屏、不置顶、不拦截防火墙，并内置 `Ctrl+Shift+Q` / `Alt+F4` / 窗口关闭按钮 / 右下角红色退出按钮），正在安装本地 `electron` 运行时，安装完成后立即为您启动演示窗口。

---

### 助手回复 (2026-12-01T16:13:14Z)

正在下载 Electron 可执行文件（`electron.exe`），完成后立刻为您拉起安全演示模式的考试客户端窗口。

---

### 助手回复 (2026-12-01T16:15:44Z)

已切换至国内镜像源（`npmmirror`）加速下载 `electron.exe`，下载完成后立刻为您启动演示模式客户端窗口。

---

### 助手回复 (2026-12-01T16:19:55Z)

已为您启动 **安全演示模式（Demo Mode）** 的 Electron 考试客户端窗口（普通可缩放带标题栏窗口，**不会全屏锁死桌面、不会置顶抢焦点、不会修改系统防火墙**）。

### 随时可安全退出的 4 种方式（绝不锁死）
1. **窗口右上角 `×` 关闭按钮**：直接像普通软件一样关闭窗口。
2. **右下角红色悬浮按钮**：点击界面右下角的 **`✕ 退出 (Ctrl+Shift+Q)`**。
3. **全局快捷键**：随时按 **`Ctrl + Shift + Q`** 或 **`Alt + F4`** 立即退出。
4. **命令行兜底终止**：如遇任意异常，可在 PowerShell 中执行 `taskkill /F /IM electron.exe`。

### 演示模式快捷体验栏（右下角悬浮条）
界面右下角自带 **🧪 演示模式** 切换条，无需启动服务端也可一键切换体验各个状态：
- **自由**：非锁屏自由模式顶栏
- **登记模式**：全屏机位登记竖排分页列表（支持 `↑/↓` 选座、`←/→` 翻页、`Tab` 切未绑/已绑、`Space/Enter` 确认）
- **锁屏检录**：考前锁屏身份核对、须知阅读、双因子签到
- **倒计时**：实名签到完成后的大字开赛倒计时
- **答题中**：顶部悬浮工具条（竞赛网页、热换座二维码、电子题面 PDF、代码打印、呼叫巡考、自学习维护）

### 下次手动启动命令
```powershell
cd d:\文档\桌面文档存储地址\团队文件\黑联项目归档\XCPC竞赛助手\xcpc-hub\clients\exam-client\app
pnpm run demo
```

---

## 第 11 轮 — 用户 (2026-12-01T16:24:04Z)

管理端起动后的初始化管理员密码是什么，如果是第一次起动随机生成的，请在控制台中打印

### 助手回复 (2026-12-01T16:25:37Z)

### 默认初始化管理员账号与密码
在 [config.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/config/config.go#L51-L52) 中：
- **默认用户名**：`admin`（可通过环境变量 `XCPC_ADMIN_USER` 或 `config.yaml` 自定义）
- **默认密码**：`admin123`（可通过环境变量 `XCPC_ADMIN_PASS` 或 `config.yaml` 自定义）
- **Admin API Token**：首次启动时在 [db.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/storage/db.go#L193-L196) 中**随机生成**（`tok_<48位十六进制>`，也可通过 `XCPC_ADMIN_TOKEN` 指定）。

### 已新增控制台启动打印
已更新 [main.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/cmd/xcpc-hub/main.go#L34-L42) 并重新编译 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe)：
- **首次初始化启动时**，控制台会醒目打印管理员账号、初始化密码及随机生成的 `API Token`；
- **非首次启动时**，控制台会打印管理员账号与当前有效的 `API Token`（密码沿用数据库已有记录）。

---

## 第 12 轮 — 用户 (2026-12-01T16:28:49Z)

[XCPC-Hub] Starting balloon-client ...
[XCPC-Launcher] Starting role='balloon-client' room='room_default' server='http://localhost:8080' client_id='balloon-client_pananniyanjie_f1362f55e7'
[AUTH] Verified worker account 'admin' for role 'balloon-client'.
[NTP] source='udp-sntp://localhost:1123' stratum=3 offset_ms=1038 rtt_ms=0 calibrated_now_ms=1796142520187 offline=false
[ERROR] Cannot resolve manifest for 'balloon-client': remote manifest HTTP 404 and offline cache unavailable: no valid signed local manifest.cache.json found for role 'balloon-client'
[XCPC-Hub] Launcher exited with error.
Press any key to continue . . .


这是为何

### 助手回复 (2026-12-01T16:31:02Z)

已定位到原因并为您补齐了服务端启动自动发布 P2P 客户端分片包的逻辑，正在完成重编译与测试，稍后同步结果。

---

### 助手回复 (2026-12-01T16:31:15Z)

### 原因说明
您的前两步都已经成功了：
1. `[AUTH] Verified worker account 'admin' for role 'balloon-client'.` — 工作机账号密码与角色权限校验已通过；
2. `[NTP] source='udp-sntp://localhost:1123'` — 毫秒级 UDP NTP 校时已通过；

报错 `remote manifest HTTP 404` 是因为：**服务端虽然内置了 CAS 分片发布接口，但之前在首次启动时没有自动扫描并发布各角色的客户端分片清单（`p2p_packages` 表为空）**，导致启动器拉取 `/api/v1/p2p/manifests/balloon-client` 时返回了 404。

### 已为您自动修复
已新增 [p2p_autopublish.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/p2p_autopublish.go) 并在 [main.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/cmd/xcpc-hub/main.go#L54) 启动时自动执行，重新编译了 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe)：
- 服务端启动时会自动将 `clients/balloon-printer` 切片签名发布为 `balloon-client` 与 `print-client`，并自动发布 `screen-client`、`command-client`、`live-client`、`exam-client` 的 P2P 清单；
- 控制台会打印类似 `[P2P] Auto-published balloon-client v2.1.0 (... files)`。

### 下一步操作
在 `xcpc-hub` 根目录重启 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 后，再次双击下载包里的 `start.bat`，启动器就会自动通过 P2P 拉取并运行气球打印客户端。

---

## 第 13 轮 — 用户 (2026-12-01T16:34:04Z)

[XCPC-Hub] Starting balloon-client ...
[XCPC-Launcher] Starting role='balloon-client' room='room_default' server='http://localhost:8080' client_id='balloon-client_pananniyanjie_f1362f55e7'
[AUTH] Verified worker account 'admin' for role 'balloon-client'.
[NTP] source='udp-sntp://localhost:1123' stratum=3 offset_ms=1034 rtt_ms=0 calibrated_now_ms=1796142821703 offline=false
[ERROR] Cannot resolve manifest for 'balloon-client': remote manifest signature verification failed for role 'balloon-client'
[XCPC-Hub] Launcher exited with error.
Press any key to continue . . .

### 助手回复 (2026-12-01T16:36:01Z)

已定位到签名校验失败原因（Go 服务端与 Rust 启动器的默认 Manifest HMAC 密钥不一致），已统一密钥并正在重编译 `xcpc-hub.exe`，稍后同步结果。

---

### 助手回复 (2026-12-01T16:36:12Z)

### 原因说明
Go 服务端在 [server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go#L65-L69) 之前使用 `cfg.TokenSecret`（默认 `xcpc-jwt-token-secret-2026`）对 P2P Manifest 进行 HMAC 签名，而 Rust 启动器在 [cas_cache.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/cas_cache.rs#L283-L296) 默认使用 `xcpc-p2p-manifest-secret-2026`（环境变量 `XCPC_MANIFEST_SIGN_KEY`）验签，两边默认密钥不一致导致签名校验失败。

### 已修复
1. 已将服务端 P2P Manifest 签名密钥统一为环境变量 `XCPC_MANIFEST_SIGN_KEY`（默认 `xcpc-p2p-manifest-secret-2026`），与 Rust 启动器完全对齐；
2. 已更新 [p2p_autopublish.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/p2p_autopublish.go) 使重启时自动用新密钥重新签名覆盖内置分片清单；
3. 已重新编译 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 并通过 `internal/api` 与 `internal/p2p` 测试。

### 下一步操作
重启 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 后，再次双击 `start.bat` 即可通过签名校验并自动拉起气球打印客户端！

---

## 第 14 轮 — 用户 (2026-12-01T16:42:22Z)

考试客户端，界面高度不对，显示的窗口只有一点高度

### 助手回复 (2026-12-01T16:43:59Z)

已定位并修复考试客户端窗口高度过小的问题，并已完成重编译与测试（7/7 通过）：

### 原因与修复内容
1. **`FREE_MODE`（自由模式）此前被收缩为 56px 顶部细条**：在 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L78-L90) 中已将 `FREE_MODE` 改为正常的居中可缩放窗口（`1080×680`，不置顶不锁屏），并在 [App.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/renderer/App.vue#L218-L253) 为自由模式补齐了完整的全窗口内容面板。
2. **`RUNNING`（离线 IDE 答题模式）顶部条打开弹窗被裁剪**：新增 `exam:set-modal-open` 联动——平时保持 `60px` 顶部悬浮条方便使用本地 IDE，点击【二维码 / 电子题面 PDF / 代码打印 / 呼叫巡考 / 维护】时自动展开至 `960×680` 居中大窗，关闭弹窗后自动收起。
3. **根容器高度补全**：在 [index.html](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/index.html#L2-L10) 为 `html`、`body`、`#app` 显式设置了 `height: 100%; width: 100%`，避免内容塌陷。

重新运行 `pnpm run demo`（或通过启动器拉起考试客户端）即可看到完整高度的窗口界面。

---

## 第 15 轮 — 用户 (2026-12-01T16:46:10Z)

启动器我希望是一个后台运行的进程，并在托盘显示图标。按住shift双击托盘图标，输入客户端解锁密码来打开调试窗口，显示日志信息和一些常见操作

### 助手回复 (2026-12-01T16:56:06Z)

正在完成最新后台托盘版 `xcpc-launcher.exe` 的 Release 编译与部署，稍后同步结果。

---

### 助手回复 (2026-12-01T16:56:28Z)

已完成 **后台静默托盘版启动器** 及 **Shift + 双击托盘密码解锁调试窗口** 的开发、编译与测试：

### 核心改动
1. **无黑框后台常驻 + Windows 系统托盘图标**
   - 在 [main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/main.rs#L1) 启用 Windows GUI 子系统（`windows_subsystem = "windows"`），并在 [downloads_bundle.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/downloads_bundle.go#L252) 中将 `start.bat` 更新为 `start "" "%~dp0xcpc-launcher.exe" ...`，双击启动后无黑框残留，自动驻留系统托盘并弹出气泡提示。
   - 保留 `--no-tray` 参数用于命令行/CI 同步调试。

2. **按住 `Shift` 双击托盘图标 → 密码解锁 → 调试与运维窗口**
   - 新增原生 Win32 模块 [tray_debug.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/tray_debug.rs)：
     - 普通点击/双击托盘无反应，**仅当按住 `Shift` 键双击托盘图标**时弹出密码解锁框；
     - 密码优先向服务端 `POST /api/v1/proctor/verify-super-pass` 实时核验（离线时自动回退校验环境变量 `XCPC_UNLOCK_PASS`，默认 `xcpc@super2026`）；
     - 验签通过后打开 **XCPC-Hub 启动器调试与运维控制台**，包含：
       - **实时滚动日志区**：展示鉴权、NTP 校时、CAS 分片清单、P2P 同步、子进程拉起与异常日志（每秒自动刷新）；
       - **常见操作按钮**：`重新拉起客户端`、`停止子进程`、`立即 NTP 校时`、`打开运行目录`、`隐藏到托盘`（点右上角 `×` 也只隐藏回托盘）、`彻底退出启动器`（安全终止子进程并移除托盘图标）。

### 构建与验证结果
- **Rust 启动器**：9/9 单元测试通过，已编译 Release 版并更新至 [xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe)。
- **Go 服务端**：已重新编译 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 并通过 `internal/api` 测试，网页下载门户打包出的 `.zip` 将自动内置最新托盘版 `xcpc-launcher.exe` 与静默 `start.bat`。

---

## 第 16 轮 — 用户 (2026-12-01T17:07:45Z)

考试客户端应该做的像是一个定制的浏览器窗口，支持最小/最大化，关闭需要二次确认退出考试。
如果你不知道怎么组织页面，请你分析这个zip包oms-client-2.1.3-Windows-x64-Release.zip的界面。

### 助手回复 (2026-12-01T17:12:52Z)

已参考 `oms-client-2.1.3-Windows-x64-Release.zip`（Qt6 WebEngine + 内置 PDF.js 定制浏览器外壳）的界面组织方式，将考试客户端重构为 **OMS 风格多标签页定制浏览器窗口**，并完成重编译与测试（7/7 通过）：

### 核心改动
1. **定制浏览器窗口外壳与最小化 / 最大化 / 二次确认退出**
   - 更新 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts) 与 [preload/index.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/preload/index.ts)：
     - 取消原有的 56px 顶部细条收缩逻辑，改为默认 `1360×860` 可自由缩放的定制浏览器窗口；
     - 顶栏支持拖拽移动，右上角提供标准 **`—` 最小化**、**`□ / ❐` 最大化/还原**、**`✕` 关闭**按钮；
     - 拦截顶栏 `✕` 点击及系统关闭事件（如 `Alt+F4` / 任务栏关闭），统一弹出 **「⚠ 确认退出考试客户端？」二次确认弹窗**（提示若只是切换本地 IDE 编码可直接点最小化，点击「确认退出考试」才会真正退出）。

2. **多标签页受控浏览器工作台**
   - 重构 [App.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/renderer/App.vue)，在 `RUNNING` / `FREE_MODE` 下展示顶部多标签页栏：
     - **`🌐 竞赛评测系统 (OJ)`**：内置 `<webview>` 受控浏览器，带后退/前进/刷新/主页与受控白名单地址栏（`main.ts` 已对所有 `<webview>` 实例自动挂载 `attachSecureBrowserGuards` 域名/URL 路径白名单拦截）；
     - **`🏠 赛场主页`**、**`📄 电子题面 PDF`**、**`🖨 代码打印`**、**`🙋 呼叫巡考`**、**`📱 热换座二维码`**、**`⚙ 维护 / 自学习`** 均以整页标签形式完整展开，不再出现弹窗被裁剪的问题。

可运行 `pnpm run demo`（在 `clients/exam-client/app` 目录下）或通过启动器直接体验新版定制考试浏览器。

---

## 第 17 轮 — 用户 (2026-12-01T17:14:14Z)

自由模式下与正常模式的区别为。网络不拦截，各种锁屏窗口启用控制条（最小化，移动，关闭）。

### 助手回复 (2026-12-01T17:16:13Z)

已按您的定义精确对齐了 **自由模式 (`FREE`)** 与 **正常模式 (`AUTO` / `MANUAL`)** 的差异，并完成 Rust 守护进程与 Electron 客户端的重编译和测试：

| 维度 | 自由模式 (`FREE`) | 正常模式 (`AUTO` / `MANUAL`) |
| --- | --- | --- |
| **网络访问** | **完全不拦截**：[policy.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/policy.rs#L114-L119) 遇到 `FREE_MODE` 自动全放行，[main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L173-L176) 同步放行内置浏览器与 `<webview>` | 按管理端下发的域名/URL 白名单强制拦截（仅豁免 `xcpc-hub` 基础设施与自学习模式） |
| **锁屏阶段窗口控制条**（考前检录 / 倒计时 / 登记 / 暂停 / 结束） | **全部启用**：可拖拽移动、可缩放、支持 `—` 最小化、`□` 最大化、`✕` 关闭（二次确认） | **全屏置顶锁定**：禁用拖拽移动、隐藏最小化/最大化/关闭按钮并显示 `🔒 考场锁屏中`，拦截系统关闭 |
| **答题中 (`RUNNING`)** | 启用定制浏览器控制条（最小化 / 最大化 / 移动 / 二次确认关闭） | 启用定制浏览器控制条（最小化 / 最大化 / 移动 / 二次确认关闭） |

### 验证结果
- **Rust `guard-service`**：4/4 测试通过，`--release` 编译完成。
- **Electron `exam-client/app`**：`npm run build`（含 `verify-release-clean`）与 `npm test`（7/7）全部通过。

---

## 第 18 轮 — 用户 (2026-12-01T17:18:47Z)

启动启动器后提示找不到shell32.dll.dll

## 第 19 轮 — 用户 (2026-12-01T17:19:07Z)

以及user.dll.dll

### 助手回复 (2026-12-01T17:19:31Z)

已修复并验证通过！

### 原因与修复
- Rust `kind = "raw-dylib"` 会自动给库名追加 `.dll` 后缀，之前写成 `"shell32.dll"` / `"user32.dll"` / `"kernel32.dll"` 导致生成了双重后缀 `shell32.dll.dll` 与 `user32.dll.dll`。
- 已在 [tray_debug.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/tray_debug.rs#L200-L245) 中统一改为 `"kernel32"`、`"user32"`、`"shell32"`，并重新编译部署到 [xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe)。

### 产物校验结果
- **PE 导入表实测**：`KERNEL32.dll`, `WS2_32.dll`, `bcryptprimitives.dll`, `msvcrt.dll`, `ntdll.dll`, `shell32.dll`, `user32.dll`（已无任何 `.dll.dll`）。
- **直接运行校验**：`xcpc-launcher.exe --version` 正常输出 `xcpc-launcher 2.0.0`（退出码 `0`），9/9 单元测试全部通过。

重新从网页下载门户下载 `.zip` 或直接替换目录里的 [xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe) 即可正常运行（托盘图标出现后，**按住 `Shift` 双击托盘图标**并输入解锁密码即可打开调试窗口）。

---

## 第 20 轮 — 用户 (2026-12-01T17:21:23Z)

为何点击start.bat起动后还是有黑框

### 助手回复 (2026-12-01T17:22:18Z)

有两个原因导致之前还能看到黑框，现已全部修复并重编译：

1. **子进程拉起 `launch.bat` 未隐藏控制台**：[main.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/launcher/src/main.rs#L639-L645) 中 `xcpc-launcher.exe` 之前调用 `cmd.exe /C launch.bat` 时没有传入 Windows 的 `CREATE_NO_WINDOW (0x08000000)` 标志，导致拉起客户端时弹出一个一直挂着的黑框。现已为 Windows 子进程加上 `CREATE_NO_WINDOW`，并重新编译至 [xcpc-launcher.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-launcher.exe)。
2. **双击 `.bat` 文件本身在 Windows 上必定会闪一下黑框**：已在 [downloads_bundle.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/downloads_bundle.go#L252-L255) 的下载包中额外内置了 **`start_silent.vbs`**（并重编译了 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe)）：
   - 双击 **`start_silent.vbs`**：**全程零黑框闪烁**，直接静默进入托盘后台运行；
   - 双击 **`start.bat`**：仅一闪即退，子进程也不会再留黑框。

---

## 第 21 轮 — 用户 (2026-12-01T17:24:54Z)

为何我同一台机器，多次起动会有不同的id

### 助手回复 (2026-12-01T17:27:11Z)

从您发的截图一眼就能看出两个原因，现已全部修复并重编译：

### 原因分析
1. **考试客户端出现多个 `dev_xxxxxxxxxxxx`（且版本号为空 `()`）**：
   - 服务端 [control_hub.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/control/control_hub.go#L112-L117) 期望的 WebSocket `HELLO` 帧格式为 `{ ver: 1, kind: "HELLO", payload: { client_id, client_type, ... } }`，并且指令帧使用 `kind: "CMD"`。
   - 此前 Electron 的 [control_ws_client.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/control_ws_client.ts) 发送的是平铺的 `{ type: "HELLO", client_id: ... }`，服务端解析不到 `client_id`，于是每次重连都通过 `newID("dev")` 随机生成一个新的 `dev_xxxxxxxxxxxx`！
   - 您截图里倒数第二行的 `pc_0ab603_97_2fa7` 才是这台机器基于物理网卡 MAC+IP 生成的**稳定唯一 ID**。
2. **Web 大屏端 (`screen_web_...` / `command_web_...`) 换标签页变 ID**：
   - [controlWs.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/shared/controlWs.ts#L24-L29) 之前把 `clientId` 存在 `sessionStorage` 里，新开标签页就会重新随机生成一个 ID。

### 已完成修复
1. 修复 [control_ws_client.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/control_ws_client.ts) 与 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L728-L749)：对齐 `ver / kind / payload` 帧协议，并在握手 URL Query 和 `X-Machine-FP` 头中同时携带稳定的 MAC+IP `client_id`（同一台物理机无论重启多少次都只会复用到同一个 `pc_xxxxxx` 记录，同时正常上报版本号 `2.1.0`、真实局域网 IP 和防火墙状态，并实时响应 `CMD` 远控指令）。
2. 将 [controlWs.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/shared/controlWs.ts#L24-L29) 改为 `localStorage` 持久化，同一浏览器反复开关 `/screen` 或 `/screen/command` 都复用同一个 ID。
3. 已重新编译 Electron 考试客户端（7/7 测试通过）、Vue 3 前端及 [xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe)。

---

### 助手回复 (2026-12-01T17:27:29Z)

[xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 也已嵌入最新前端重新编译完成，重启服务端与客户端后同一台机器将始终保持唯一固定 ID。

---

## 第 22 轮 — 用户 (2026-12-01T17:28:49Z)

为何我绑定机位时按空格选定后绑定一直未成功，且进入绑定模式后，没有自动全屏+激活窗口

### 助手回复 (2026-12-01T17:30:41Z)

两个问题都已精确定位并修复：

### 1. 按空格选定后绑定未成功的原因与修复
- **原因**：Electron 主进程 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L554-L567) 调用 `POST /registration/claim` 时发送的字段名是 `device_id` / `mac_addr` / `ip_addr`，而服务端 [server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go#L1921-L1947) 读取的是 `client_id` / `mac` / `ip`，导致服务端拿到空的 `client_id` 并返回 `400`。
- **修复**：客户端已改为发送 `client_id` / `mac` / `ip` / `subnet`（并使用当前赛事 `bootstrap.contest.id`），服务端同时也做了双字段兼容，按空格/回车即可立即完成绑定并弹出大字座位确认屏。

### 2. 进入登记模式后未自动全屏 + 激活窗口的原因与修复
- **原因**：之前 `applyWindowModeForStage` 把 `isFreeMode()` 放在前面判断，当管理端从自由模式切入 `SEAT_REGISTRATION` 时被自由模式分支提前 `return` 了，且没有调用 `restore()` + `show()` + `focus()`。
- **修复**：在 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L60-L72) 中将 `SEAT_REGISTRATION` 提升为最高优先级：一旦进入登记模式，无论窗口之前是否最小化或在后台，都会立即 `restore() -> show() -> setAlwaysOnTop(true) -> setFullScreen(true) -> focus()`，自动全屏置顶并激活键盘焦点，志愿者直接按 `↑/↓/空格` 即可操作。

Electron 考试客户端已重编译并通过全部 7/7 测试，服务端 `xcpc-hub.exe` 也正在同步重编译。

---

### 助手回复 (2026-12-01T17:30:53Z)

[xcpc-hub.exe](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/bin/xcpc-hub.exe) 也已重编译并通过全部 API 测试，重启服务端和客户端即可生效。

---

## 第 23 轮 — 用户 (2026-12-01T17:32:03Z)

请检查是否还有类似的字段不匹配问题

### 助手回复 (2026-12-01T17:34:49Z)

全量排查了 **Go 服务端 ↔ Vue 3 管理端 ↔ Electron 客户端 ↔ Rust 防火墙守护进程** 之间的 JSON / 枚举契约，共查出并修复了 **3 处同类字段/枚举不匹配问题**：

| # | 涉及接口 / 模块 | 原不匹配点 | 修复方案 |
| --- | --- | --- | --- |
| 1 | **网络白名单策略 (`PUT /network-policy`)** | 服务端 [network_policy.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/proctor/network_policy.go#L116) 与 Rust [policy.rs](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/guard-service/src/policy.rs#L12) 要求 `enforce_mode` 为 `MANDATORY` / `AUDIT_ONLY` / `DISABLED`；但管理端 [LearningTab.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/web/src/modules/admin/tabs/LearningTab.vue#L229-L233) 之前发的是小写 `disabled` / `allowlist_enforce` / `learning_passthrough`，保存会报 400 | 全部统一为 `MANDATORY` / `AUDIT_ONLY` / `DISABLED`（同步对齐 `@xcpc/shared` 与 `local_config_store.ts`） |
| 2 | **登记模式已绑状态 (`GET /registration/seats`)** | 服务端 [registration.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/domain/room/registration.go#L23) 返回 `is_bound`，客户端 [SeatRegistrationOverlay.vue](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/renderer/SeatRegistrationOverlay.vue#L251-L253) 之前读的是 `item.bound` | 统一改为 `is_bound` |
| 3 | **离线告警回传 (`POST /proctor/offline-flush`)** | 服务端 [server_api.go](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/server/internal/api/server_api.go#L1988-L1993) 期望 `client_id` + `items: [{ event_key, alert_type, severity, title, detail: {...}, video_offset_sec }]`，客户端 [main.ts](file:///d:/文档/桌面文档存储地址/团队文件/黑联项目归档/XCPC竞赛助手/xcpc-hub/clients/exam-client/app/src/main/main.ts#L171-L189) 之前发的是 `device_id` + `events` + 字符串 `detail` | 统一对齐为 `client_id` + `items` 结构（并使用当前赛事 `bootstrap.contest.id`） |

其余新接口（`PUT /awards`、`PUT /control-mode`、`PUT /rooms/{rid}/vector`、`POST /downloads/bundle/{appId}`、`POST /learning/samples`、`control/ws` 帧格式）均已逐一核对一致。

### 重新构建与验证
- **Vue 3 Web 前端**：`pnpm typecheck && pnpm build` 零错误通过；
- **Electron 考试客户端**：`npm run build && npm test`（7/7 通过）；
- **Go 服务端 (`bin/xcpc-hub.exe`)**：已嵌入最新前端重编译，`internal/api` 测试全部通过。

---

