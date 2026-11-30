# ZJYYCOJ 上游协同扩展接口规范 (v1.0)

本文档定义 **ZJYYCOJ (`https://acm.creative3605.com`)** 与 **`xcpc-hub` 竞赛协同中枢** 之间的双层对接规范：
- **Level 0（现网零改动基线模式）**：`xcpc-hub` 已原生兼容 ZJYYCOJ 现网 `/api/resolver-api/contests/{cid}/event-feed`（Basic Auth + `since_token` 增量续传）与开放平台 `/open-platform/api`（OAuth2 + AppAPI），并在 `xcpc-hub` 侧无侵入叠加高校/学院、分组、短座位号 `label`、三维坐标 `location`、唯一气球色卡与国内奖项。
- **Level 1（同团队协同增强模式）**：建议 ZJYYCOJ 后端按需逐步补充以下 4 项扩展能力，`xcpc-hub` 探测到对应能力后将自动启用零延迟增强流转。

---

## 1. 赛时 `resolver-api/event-feed` 实时推流与封榜双视图扩展

### 请求
```http
GET /api/resolver-api/contests/{contestId}/event-feed?stream=true&since_token={token}&view=admin
Authorization: Basic base64("resolver-{contestId}:{secret}")
```

### 扩展约定
1. **`stream=true` 长连接推送**：
   - 响应头携带 `Content-Type: application/x-ndjson; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`；
   - 新提交/判题产生时毫秒级追加输出单行 JSON + `\n` 并立即 Flush；
   - 空闲每 `15s` 输出单独 `\n` 作为保活心跳，比赛 `end_of_updates` 后正常关闭流。
2. **`view=admin | public` 封榜期判题策略**：
   - 当 `view=admin`（供 `xcpc-hub` 核心中枢拉取）时，**即使处于封榜期也持续输出真实 `judgement_type_id`（AC/WA/TLE...）**，由 `xcpc-hub` 在下游出口按角色（`public` 裁剪置 Pending、`balloon`/`staff`/`admin` 放行真实结果）统一做安全隔离，从而保障封榜期内部气球/裁判实时监控不断流。
3. **重判（Rejudge）幂等递增事件**：
   - 当某提交发生重判时，输出新的 `judgements` 事件（新 `id` 如 `{subId}-1` 或更新同 `id` 携带新 `token`），`xcpc-hub` 自动重算榜单并标记气球异常回撤提醒。

---

## 2. `teams` 与 `submissions` 事件审计与本地化可选扩展字段

在现有 `teams` 事件 `data` 对象中支持附带以下可选字段（向后兼容标准 CLICS 解析器）：
```json
{
  "id": "2001652806216888320",
  "name": "张晨益",
  "label": "302-015",
  "hidden": false,
  "organization_name": "浙江育英职业技术学院",
  "department_name": "数字技术学院",
  "class_name": "25大数据A",
  "student_no": "25230101",
  "is_girl_team": false
}
```

在现有 `submissions` 事件 `data` 对象中支持附带**提交源审计字段**（仅在 `view=admin` 返回，用于 `xcpc-hub` 异地代考与串号反作弊关联引擎）：
```json
{
  "id": "376345",
  "team_id": "2001652806216888650",
  "problem_id": "2002041439885242368",
  "language_id": "2",
  "time": "2025-12-20T13:00:09.000+08:00",
  "contest_time": "0:00:09.000",
  "x_client_ip": "192.168.30.15",
  "x_session_id": "sess_9f82c1"
}
```
> 当 `x_client_ip` 与该队伍在 `xcpc-hub` 机房管理系统中绑定的 `Seat.bound_ip` 不一致时，`xcpc-hub` 监考口将在 1 秒内触发**【账号异地提交/串号登录】**特高危红标告警。

---

## 3. 赛前报名定稿一键批量建队接口（应用级 Open-API）

### 请求
```http
POST /api/open-api/app/contest/teams/batch-upsert
Authorization: Bearer {client_token}
Content-Type: application/json
```
```json
{
  "contestId": "2001181846209679360",
  "teams": [
    {
      "externalId": "XCPC2026-001",
      "username": "team001",
      "passwordPlain": "A9k2M7pQ",
      "displayName": "25信安A 陈旌",
      "organizationName": "浙江育英职业技术学院",
      "seatLabel": "302-001",
      "isStar": false,
      "boundAccountIds": ["1890012345678901234"]
    }
  ]
}
```

### 响应
```json
{
  "code": 0,
  "msg": "操作成功",
  "result": {
    "mappings": [
      {
        "externalId": "XCPC2026-001",
        "teamAccountId": "2001652806216888320",
        "username": "team001"
      }
    ]
  }
}
```

---

## 4. 站内代码打印与安全登录 Webhook 扩展

在 ZJYYCOJ 现有 Webhook 信封（`X-OJ-Event-Id` / `X-OJ-Signature` HMAC-SHA256）基础上启用以下两个事件类型：
1. **`CONTEST_PRINT_REQUEST`**：选手在 OJ 网页内点击代码打印时触发，`data` 包含 `{ contestId, teamAccountId, languageName, sourceCode, clientIp }`，由 `xcpc-hub` 统一限流、加盖大字机位封面与 `PRT` 二维码并路由至对应机房激光打印机；
2. **`CONTEST_ACCOUNT_LOGIN`**：竞赛专用账号发生登录时触发，`data` 包含 `{ contestId, teamAccountId, clientIp, userAgent, loginTime }`，由 `xcpc-hub` 实时比对本机位硬件会话，捕获场外同时登录行为。
