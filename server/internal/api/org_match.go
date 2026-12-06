package api

import (
	"strings"
	"unicode"
)

// 导入名单时识别学校：统一全角 / 半角、去掉空白与括号，按全称、简称、别名匹配。
// 识别到即并入已有学校；识别不到时新建，同一批次内名称相同（归一化后）的只建一个。

type orgCandidate struct {
	ID    string
	Name  string
	Names []string // 归一化后的全称、简称、英文简称、别名
}

// normOrgName 归一化学校名称：全角转半角、去空白与各类括号、英文小写。
func normOrgName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r == 0x3000 {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || strings.ContainsRune("()（）[]【】<>《》·.,，、-_—'\"“”", r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// stripCampus 去掉末尾的校区 / 分校说明，例如“某某大学(南校区)”“某某大学本部”。
func stripCampus(n string) string {
	for _, suf := range []string{"校区", "分校", "本部"} {
		if i := strings.LastIndex(n, suf); i > 0 && i+len(suf) == len(n) {
			// 找到“大学 / 学院 / 学校”结尾作为截断点
			head := n[:i]
			for _, end := range []string{"大学", "学院", "学校", "university", "college"} {
				if j := strings.LastIndex(head, end); j > 0 {
					return head[:j+len(end)]
				}
			}
		}
	}
	return n
}

type orgMatcher struct {
	cands []orgCandidate
	exact map[string]int
}

func newOrgMatcher(cands []orgCandidate) *orgMatcher {
	m := &orgMatcher{cands: cands, exact: map[string]int{}}
	for i, c := range cands {
		for _, n := range c.Names {
			if n == "" {
				continue
			}
			if _, ok := m.exact[n]; !ok {
				m.exact[n] = i
			}
			if sc := stripCampus(n); sc != n {
				if _, ok := m.exact[sc]; !ok {
					m.exact[sc] = i
				}
			}
		}
	}
	return m
}

// Match 返回匹配的学校下标（-1 表示没有），以及相似学校（用于提示）。
func (m *orgMatcher) Match(name string) (idx int, similar string) {
	n := normOrgName(name)
	if n == "" {
		return -1, ""
	}
	if i, ok := m.exact[n]; ok {
		return i, ""
	}
	if i, ok := m.exact[stripCampus(n)]; ok {
		return i, ""
	}
	for _, c := range m.cands {
		for _, cn := range c.Names {
			if cn == "" {
				continue
			}
			if strings.Contains(cn, n) || strings.Contains(n, cn) || sharedPrefixRunes(cn, n) >= 4 {
				return -1, c.Name
			}
		}
	}
	return -1, ""
}

// Add 把新建的学校加入匹配表，后续同名行直接并入。
func (m *orgMatcher) Add(c orgCandidate) int {
	m.cands = append(m.cands, c)
	i := len(m.cands) - 1
	for _, n := range c.Names {
		if n != "" {
			m.exact[n] = i
			m.exact[stripCampus(n)] = i
		}
	}
	return i
}
