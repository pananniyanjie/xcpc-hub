package api

import (
	"strings"
	"testing"
)

// 榜单计算按提交关联评测结果。缺少索引时回放期间每次刷新榜单都要全表扫描评测表，
// 大屏轮询与回放写入争用数据库，服务器表现为卡死（真实 4652 行事件流 100× 回放：单次榜单 870ms → 36ms）。
func TestScoreboardJoinUsesIndex(t *testing.T) {
	srv, _ := newTestAPIServer(t)
	rows, err := srv.Store.DB.Query(`EXPLAIN QUERY PLAN
		SELECT s.id FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = 'x'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		_ = rows.Scan(&id, &parent, &notused, &detail)
		plan = append(plan, detail)
	}
	joined := strings.Join(plan, " | ")
	if !strings.Contains(joined, "idx_judgements_submission") {
		t.Fatalf("judgements join not indexed: %s", joined)
	}
}
