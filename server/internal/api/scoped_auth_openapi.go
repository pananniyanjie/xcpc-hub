package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"xcpc-hub/server/internal/cds"
)

var roleModuleScopes = map[string]map[string]bool{
	"admin":     {"*": true},
	"staff":     {"*": true},
	"proctor":   {"proctor": true, "scan": true, "rooms": true, "devices": true, "export": true},
	"balloon":   {"balloons": true, "prints": true, "scan": true, "export": true},
	"presAdmin": {"photos": true, "screens": true, "awards": true, "broadcasts": true, "export": true},
}

// requireScopedStaff enforces role authentication, module-level scope, and room-level scope.
func (s *Server) requireScopedStaff(module string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, role := s.CDS.ResolveCaller(r)
		if username == "anonymous" && role == "public" {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要授权工作人员 Token 或管理员凭据"})
			return
		}
		if !cds.IsPrivilegedRole(role) {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "当前角色无权访问工作人员接口"})
			return
		}

		// 1. Module scope check
		allowedMods := roleModuleScopes[role]
		if !allowedMods["*"] && !allowedMods[module] {
			respondJSON(w, http.StatusForbidden, map[string]string{
				"error":  "token module scope denied",
				"role":   role,
				"module": module,
			})
			return
		}

		// 2. Room scope check (if user has non-empty room_scopes JSON array)
		var scopesRaw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_scopes, '[]') FROM portal_users WHERE username = ?`, username).Scan(&scopesRaw)
		var roomScopes []string
		_ = json.Unmarshal([]byte(scopesRaw), &roomScopes)
		if len(roomScopes) > 0 {
			targetRoom := strings.TrimSpace(r.PathValue("rid"))
			if targetRoom == "" {
				targetRoom = strings.TrimSpace(r.URL.Query().Get("room_id"))
			}
			if targetRoom == "" {
				targetRoom = strings.TrimSpace(r.Header.Get("X-Room-ID"))
			}
			if targetRoom != "" {
				allowed := false
				for _, rs := range roomScopes {
					if rs == "*" || rs == targetRoom {
						allowed = true
						break
					}
				}
				if !allowed {
					respondJSON(w, http.StatusForbidden, map[string]string{
						"error":       "token room scope denied",
						"target_room": targetRoom,
					})
					return
				}
			}
		}

		next(w, r)
	}
}

func opDoc(tag, summary string, staffAuth bool) map[string]interface{} {
	doc := map[string]interface{}{
		"tags":    []string{tag},
		"summary": summary,
		"responses": map[string]interface{}{
			"200": map[string]string{"description": "OK"},
		},
	}
	if staffAuth {
		doc["security"] = []map[string][]string{{"BearerToken": {}}, {"BasicAuth": {}}}
		doc["responses"].(map[string]interface{})["401"] = map[string]string{"description": "Unauthorized"}
		doc["responses"].(map[string]interface{})["403"] = map[string]string{"description": "Forbidden (module or room scope denied)"}
	}
	return doc
}

func buildFullOpenAPISpec() map[string]interface{} {
	return map[string]interface{}{
		"openapi": "3.1.0",
		"info": map[string]interface{}{
			"title":       "XCPC-Hub 全流程数字化办赛协同平台 OpenAPI 中心",
			"version":     "2.0.0",
			"description": "所有赛务、增强型 CDS (CLICS 2023-06)、OAuth2 与报名导入、设备远控、扫码闭环、机房矢量图、气球小票、摄影中心、自学习监考、颁奖与导出接口完整规范。写操作与敏感接口受模块/机房作用域 Token 保护。",
		},
		"components": map[string]interface{}{
			"securitySchemes": map[string]interface{}{
				"BearerToken": map[string]string{"type": "http", "scheme": "bearer"},
				"BasicAuth":   map[string]string{"type": "http", "scheme": "basic"},
			},
		},
		"paths": map[string]interface{}{
			// CLICS 2023-06 & Presentation & Media
			"/api":                                     map[string]interface{}{"get": opDoc("CLICS", "CLICS API 根元信息", false)},
			"/api/contests":                            map[string]interface{}{"get": opDoc("CLICS", "CLICS 赛事列表", false)},
			"/api/contests/{cid}":                      map[string]interface{}{"get": opDoc("CLICS", "CLICS 单赛事详情", false)},
			"/api/contests/{cid}/state":                map[string]interface{}{"get": opDoc("CLICS", "CLICS 赛事实时状态", false)},
			"/api/contests/{cid}/teams":                map[string]interface{}{"get": opDoc("CLICS", "CLICS 队伍列表 (含照片/座位注入)", false)},
			"/api/contests/{cid}/problems":             map[string]interface{}{"get": opDoc("CLICS", "CLICS 题目列表 (含气球色)", false)},
			"/api/contests/{cid}/organizations":        map[string]interface{}{"get": opDoc("CLICS", "CLICS 组织/学校列表", false)},
			"/api/contests/{cid}/groups":               map[string]interface{}{"get": opDoc("CLICS", "CLICS 队伍组别列表", false)},
			"/api/contests/{cid}/submissions":          map[string]interface{}{"get": opDoc("CLICS", "CLICS 提交列表", false)},
			"/api/contests/{cid}/judgements":           map[string]interface{}{"get": opDoc("CLICS", "CLICS 判题结果列表 (按封榜角色裁剪)", false)},
			"/api/contests/{cid}/clarifications":       map[string]interface{}{"get": opDoc("CLICS", "CLICS 澄清列表", false)},
			"/api/contests/{cid}/awards":               map[string]interface{}{"get": opDoc("CLICS", "CLICS 奖项列表 (供官方 Resolver 消费)", false)},
			"/api/contests/{cid}/scoreboard":           map[string]interface{}{"get": opDoc("CLICS", "CLICS 实时排行榜", false)},
			"/api/contests/{cid}/event-feed":           map[string]interface{}{"get": opDoc("CLICS", "CLICS 2023-06 NDJSON 事件流 (支持 since_token 与封榜角色裁剪)", false)},
			"/presentation/ws":                         map[string]interface{}{"get": opDoc("Presentation", "ICPC Tools Presentation Client/Admin WebSocket", false)},
			"/api/v1/control/ws":                       map[string]interface{}{"get": opDoc("Control", "全终端统一远程控制 WSS 通道", false)},
			"/api/v1/time":                             map[string]interface{}{"get": opDoc("System", "两级 NTP 校准毫秒时钟状态", false)},
			"/api/v1/system/db-status":                 map[string]interface{}{"get": opDoc("System", "数据库驱动、连接池健康度与延迟只读监控（脱敏不含密码）", true)},

			// Auth & OAuth2 & Registration
			"/api/v1/auth/login":                       map[string]interface{}{"post": opDoc("Auth", "统一角色账号密码登录", false)},
			"/api/v1/auth/users":                       map[string]interface{}{"get": opDoc("Auth", "查询工作人员/角色账号列表", true), "post": opDoc("Auth", "创建或更新工作人员/角色账号与作用域", true)},
			"/api/v1/oauth/zjyycoj/authorize":          map[string]interface{}{"get": opDoc("OAuth2", "生成 ZJYYCOJ OAuth2 授权跳转链接与防 CSRF state", false)},
			"/api/v1/oauth/zjyycoj/callback":           map[string]interface{}{"get": opDoc("OAuth2", "处理 ZJYYCOJ OAuth2 回调并绑定上游 OJ 账号", false)},
			"/api/v1/contests/{cid}/teams/batch":       map[string]interface{}{"post": opDoc("Registration", "JSON 批量导入参赛队伍", true)},
			"/api/v1/contests/{cid}/teams/import-csv":  map[string]interface{}{"post": opDoc("Registration", "CSV 批量导入参赛队伍 (返回行级校验错误)", true)},
			"/api/v1/contests/{cid}/teams/upstream-mapping": map[string]interface{}{"get": opDoc("Registration", "导出队伍与上游 OJ 账号及机位映射表 (JSON/CSV)", true)},
			"/api/v1/contests/{cid}/register":          map[string]interface{}{"post": opDoc("Registration", "公开队伍自助报名", false)},
			"/api/v1/views/team/{cid}/{tid}":           map[string]interface{}{"get": opDoc("Views", "参赛队伍专属工作台数据", false)},
			"/api/v1/views/coach/{cid}/{orgId}":        map[string]interface{}{"get": opDoc("Views", "带队教练本校队伍视图数据", false)},

			// Contests & Config
			"/api/v1/contests":                         map[string]interface{}{"get": opDoc("Contests", "查询赛务赛事列表", false), "post": opDoc("Contests", "创建或更新赛事", true)},
			"/api/v1/contests/{cid}/config":            map[string]interface{}{"put": opDoc("Contests", "动态修改赛事全量配置", true)},
			"/api/v1/contests/{cid}/stage":             map[string]interface{}{"post": opDoc("Contests", "推进全场/单机房 7 阶段考试状态机", true)},
			"/api/v1/contests/{cid}/adapter/start":     map[string]interface{}{"post": opDoc("Contests", "启动 ZJYYCOJ / DOMjudge 上游事件流同步", true)},
			"/api/v1/contests/{cid}/adapter/replay":    map[string]interface{}{"post": opDoc("Contests", "回放本地 NDJSON 历史赛事数据", true)},
			"/api/v1/contests/{cid}/inherit":           map[string]interface{}{"post": opDoc("Contests", "热身赛 -> 正式赛排座与配置一键继承", true)},
			"/api/v1/contests/{cid}/client-bootstrap":  map[string]interface{}{"get": opDoc("Contests", "考试端拉取离线优先配置包与机房身份绑定", false)},

			// Rooms, Seats & Materials
			"/api/v1/rooms":                            map[string]interface{}{"get": opDoc("Rooms", "查询机房与矢量平面图列表", false)},
			"/api/v1/rooms/vector-batch":               map[string]interface{}{"post": opDoc("Rooms", "创建矢量机房平面图并快速批量编号机位", true)},
			"/api/v1/rooms/{rid}/vector":               map[string]interface{}{"put": opDoc("Rooms", "保存机房矢量平面图与机位坐标", true)},
			"/api/v1/contests/{cid}/seats":             map[string]interface{}{"get": opDoc("Rooms", "查询赛事排座总表", false)},
			"/api/v1/contests/{cid}/seats/auto-assign": map[string]interface{}{"post": opDoc("Rooms", "防作弊同校隔位自动排座", true)},
			"/api/v1/contests/{cid}/seats/hot-swap":    map[string]interface{}{"post": opDoc("Rooms", "1 秒 8 路联动事务热换座", true)},
			"/api/v1/contests/{cid}/seats/locate":           map[string]interface{}{"get": opDoc("Rooms", "按姓名/学号查询所属机房、座位与矢量坐标", false)},
			"/api/v1/contests/{cid}/materials/{kind}":       map[string]interface{}{"get": opDoc("Rooms", "生成 A4 带码桌签/参赛证/密码条/名单/签到表 UTF-8 中文 PDF", true)},
			"/api/v1/contests/{cid}/registration/seats":     map[string]interface{}{"get": opDoc("Registration", "全屏登记模式：获取自然升序排列的未绑定/已绑定机位实时列表", false)},
			"/api/v1/contests/{cid}/registration/claim":     map[string]interface{}{"post": opDoc("Registration", "全屏登记模式：后来者抢占绑定机位并自动释放原绑定机器", false)},
			"/api/v1/contests/{cid}/network-policy":         map[string]interface{}{"get": opDoc("Proctor", "获取考场 UFW/WFP/VPN 网络白名单策略", false), "put": opDoc("Proctor", "更新考场网站/域名白名单并实时热推全场客户端", true)},
			"/api/v1/contests/{cid}/proctor/offline-flush":  map[string]interface{}{"post": opDoc("Proctor", "考试端断网恢复后批量补传离线缓存违规事件", false)},

			// Balloons & Code Print
			"/api/v1/contests/{cid}/balloons":          map[string]interface{}{"get": opDoc("Logistics", "查询气球任务列表", false)},
			"/api/v1/contests/{cid}/balloons/pause":    map[string]interface{}{"post": opDoc("Logistics", "切换气球小票开始打印/暂停打印", true)},
			"/api/v1/balloons/{id}/printed":            map[string]interface{}{"post": opDoc("Logistics", "回执小票已打印 (支持打印即签收)", false)},
			"/api/v1/balloons/{id}/delivered":          map[string]interface{}{"post": opDoc("Logistics", "确认气球已送达签收", false)},
			"/api/v1/balloons/{id}/reprint":            map[string]interface{}{"post": opDoc("Logistics", "触发气球小票重打", true)},
			"/api/v1/contests/{cid}/receipt-template":  map[string]interface{}{"get": opDoc("Logistics", "获取 58/80mm 小票模板", false), "put": opDoc("Logistics", "保存并热推 58/80mm 小票模板", true)},
			"/api/v1/contests/{cid}/prints":            map[string]interface{}{"get": opDoc("Logistics", "查询代码打印队列", false), "post": opDoc("Logistics", "提交代码打印任务", false)},
			"/api/v1/prints/{id}/pdf":                  map[string]interface{}{"get": opDoc("Logistics", "下载带封面二维码的代码打印 PDF", false)},

			// Photography Center
			"/api/v1/contests/{cid}/photos/checklist":  map[string]interface{}{"get": opDoc("Photo", "摄影中心冲奖队实拍清单", false)},
			"/api/v1/contests/{cid}/photos":            map[string]interface{}{"post": opDoc("Photo", "按座位号/扫码上传现场照片", true)},
			"/api/v1/contests/{cid}/visual-mode":       map[string]interface{}{"put": opDoc("Photo", "切换滚榜/颁奖视觉模式 (校徽/头像/现场照)", true)},

			// Proctor, Self-Learning, Helpdesk, Broadcasts
			"/api/v1/contests/{cid}/checkin/advance":        map[string]interface{}{"post": opDoc("Proctor", "推进选手 7 阶段核验签到状态", false)},
			"/api/v1/proctor/verify-super-pass":             map[string]interface{}{"post": opDoc("Proctor", "校验超级密码以开启自学习模式", false)},
			"/api/v1/contests/{cid}/learning/samples":       map[string]interface{}{"get": opDoc("Proctor", "查询自学习基线样本列表", true), "post": opDoc("Proctor", "上报自学习基线样本", false)},
			"/api/v1/contests/{cid}/learning/tag":           map[string]interface{}{"post": opDoc("Proctor", "标记样本 IGNORE/WATCH/BLOCK 三态策略", true)},
			"/api/v1/contests/{cid}/proctor/alerts":         map[string]interface{}{"get": opDoc("Proctor", "查询监考告警列表", true)},
			"/api/v1/contests/{cid}/proctor/alerts/{id}/status": map[string]interface{}{"post": opDoc("Proctor", "更新监考告警处置状态", true)},
			"/api/v1/contests/{cid}/helpdesk":               map[string]interface{}{"get": opDoc("Proctor", "查询求助工单列表", true), "post": opDoc("Proctor", "选手提交现场求助工单", false)},
			"/api/v1/contests/{cid}/helpdesk/{id}/resolve":  map[string]interface{}{"post": opDoc("Proctor", "办结求助工单", true)},
			"/api/v1/contests/{cid}/broadcasts":             map[string]interface{}{"get": opDoc("Proctor", "查询赛场广播记录", false), "post": opDoc("Proctor", "下发全场/分机房紧急广播", true)},

			// Devices & Scan
			"/api/v1/devices":                          map[string]interface{}{"get": opDoc("Devices", "查询全部在线/离线终端设备", true)},
			"/api/v1/devices/command":                  map[string]interface{}{"post": opDoc("Devices", "按设备/机房/全场下发远控指令", true)},
			"/api/v1/scan/dev-qr/{clientId}":           map[string]interface{}{"get": opDoc("Scan", "生成动态签名 DEV 设备二维码", false)},
			"/api/v1/staff/scan/resolve":               map[string]interface{}{"post": opDoc("Scan", "解析 XCPC1 全介质码并返回目的地导航", true)},
			"/api/v1/staff/scan/action":                map[string]interface{}{"post": opDoc("Scan", "执行扫码快捷联动动作", true)},

			// Awards, Command Center, Downloads, P2P, Export
			"/api/v1/contests/{cid}/awards/compute":    map[string]interface{}{"post": opDoc("Awards", "计算金银铜/一二三等奖并同步 CLICS /awards", true)},
			"/api/v1/contests/{cid}/ceremony/slides":   map[string]interface{}{"get": opDoc("Awards", "获取分页颁奖典礼幻灯片数据", false)},
			"/api/v1/contests/{cid}/certificates/issue": map[string]interface{}{"post": opDoc("Awards", "批量签发带 AWD 防伪核验码电子证书", true)},
			"/api/v1/verify/certificate/{code}":        map[string]interface{}{"get": opDoc("Awards", "公开核验证书防伪码真伪", false)},
			"/api/v1/command-center/{cid}":             map[string]interface{}{"get": opDoc("Screen", "指挥中心三口轮播聚合大屏数据", false)},
			"/api/v1/downloads/catalog":                map[string]interface{}{"get": opDoc("Downloads", "客户端统一网页下载目录", false)},
			"/api/v1/p2p/manifests/{appId}":            map[string]interface{}{"get": opDoc("P2P", "获取 CAS 分片清单", false)},
			"/api/v1/p2p/peers/announce":               map[string]interface{}{"post": opDoc("P2P", "同网段 LAN Peer 注册与查询", false)},
			"/api/v1/p2p/chunks/{sha256}":              map[string]interface{}{"get": opDoc("P2P", "下载指定 SHA-256 分片 (支持 307 导流)", false)},
			"/api/v1/contests/{cid}/export/{resource}": map[string]interface{}{"get": opDoc("Export", "一键导出格式化 Excel (.xlsx)", true)},
		},
	}
}
