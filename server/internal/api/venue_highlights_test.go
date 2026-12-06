package api

import "testing"

func TestComputeHighlights(t *testing.T) {
	subs := []hlSub{
		{ID: "1", Team: "a", Prob: "A", Sec: 60, Verdict: "AC"},  // a: 一血A、破零、领先（首位）
		{ID: "2", Team: "b", Prob: "A", Sec: 120, Verdict: "AC"}, // b: 破零
		{ID: "3", Team: "b", Prob: "B", Sec: 180, Verdict: "AC"}, // b: 一血B、登顶
		{ID: "4", Team: "b", Prob: "C", Sec: 240, Verdict: "CE"}, // 编译错误不打断连杀
		{ID: "5", Team: "b", Prob: "C", Sec: 300, Verdict: "AC"}, // b: 三杀、一血C、AK
		{ID: "6", Team: "a", Prob: "B", Sec: 310, Verdict: "WA"},
	}
	for i := 0; i < 11; i++ {
		subs = append(subs, hlSub{ID: "c" + string(rune('a'+i)), Team: "c", Prob: "B", Sec: float64(400 + i), Verdict: "WA"})
	}
	subs = append(subs, hlSub{ID: "cz", Team: "c", Prob: "B", Sec: 500, Verdict: "AC"}) // 第 12 次通过 → 坚持不懈 10
	got := computeHighlights(subs, 3, 20)
	kinds := map[string]int{}
	for _, h := range got {
		kinds[h.Kind+":"+h.TeamID]++
	}
	want := map[string]int{
		"first_blood:a": 1, "first_solve:a": 1, "first_solve:b": 1, "first_blood:b": 2,
		"take_lead:b": 1, "multi_kill:b": 1, "ak:b": 1, "first_solve:c": 1, "persist:c": 1,
	}
	for k, v := range want {
		if kinds[k] != v {
			t.Errorf("%s = %d, want %d (all=%v)", k, kinds[k], v, kinds)
		}
	}
	for _, h := range got {
		if h.Kind == "persist" && h.Count != 10 {
			t.Errorf("persist count = %d", h.Count)
		}
		if h.Kind == "take_lead" && h.PrevTeamID != "a" {
			t.Errorf("take_lead prev = %s", h.PrevTeamID)
		}
	}
	// 中间有错误提交则连杀中断
	got = computeHighlights([]hlSub{
		{Team: "x", Prob: "A", Sec: 1, Verdict: "AC"}, {Team: "x", Prob: "B", Sec: 2, Verdict: "AC"},
		{Team: "x", Prob: "C", Sec: 3, Verdict: "WA"}, {Team: "x", Prob: "C", Sec: 4, Verdict: "AC"},
	}, 5, 20)
	for _, h := range got {
		if h.Kind == "multi_kill" {
			t.Errorf("unexpected multi kill %+v", h)
		}
	}
}
