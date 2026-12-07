package api

import (
	"math"
	"sort"
)

// 排座分散算法：按机房平面图上的真实坐标计算距离（不依赖行列号），
// 让同校 / 同班 / 同性别的参赛方之间至少隔开 gap 个机位。
//
// 距离单位：“机位”。每个机房取相邻机位间距的中位数作为 1 个机位，
// 相邻 = 1，斜对角 ≈ 1.4，中间隔一个 = 2。要求隔开 gap 个机位即距离 ≥ gap+1。
//
// 做法：先按机位顺序逐个挑选与已就座邻居冲突最小的参赛方（同冲突时优先人数多的学校，避免末尾扎堆），
// 再对仍有冲突的机位尝试两两互换，直到不能再减少冲突。

type seatPoint struct {
	Room string
	X, Y float64
	Pool int // 0 正式、1 打星单独区域
}

type seatPerson struct {
	School, Class, Gender string
	Pool                  int
}

type seatWeights struct {
	School, Class, Gender float64
}

const seatTolerance = 0.25

// roomPitch 返回每个机房“1 个机位”的长度（相邻机位最近距离的中位数）。
func roomPitch(seats []seatPoint) map[string]float64 {
	byRoom := map[string][]int{}
	for i, s := range seats {
		byRoom[s.Room] = append(byRoom[s.Room], i)
	}
	out := map[string]float64{}
	for room, idx := range byRoom {
		var nn []float64
		for _, i := range idx {
			best := math.Inf(1)
			for _, j := range idx {
				if i == j {
					continue
				}
				if d := math.Hypot(seats[i].X-seats[j].X, seats[i].Y-seats[j].Y); d > 0 && d < best {
					best = d
				}
			}
			if !math.IsInf(best, 1) {
				nn = append(nn, best)
			}
		}
		p := 1.0
		if len(nn) > 0 {
			sort.Float64s(nn)
			p = nn[len(nn)/2]
		}
		out[room] = p
	}
	return out
}

type seatGraph struct {
	nbr  [][]int
	dist [][]float64 // 以“机位”为单位
}

// buildSeatGraph 只连接 radius 个机位以内、同一机房的机位。
func buildSeatGraph(seats []seatPoint, radius float64) seatGraph {
	pitch := roomPitch(seats)
	g := seatGraph{nbr: make([][]int, len(seats)), dist: make([][]float64, len(seats))}
	for i := range seats {
		for j := range seats {
			if i == j || seats[i].Room != seats[j].Room {
				continue
			}
			d := math.Hypot(seats[i].X-seats[j].X, seats[i].Y-seats[j].Y) / pitch[seats[i].Room]
			if d < radius {
				g.nbr[i] = append(g.nbr[i], j)
				g.dist[i] = append(g.dist[i], d)
			}
		}
	}
	return g
}

// pairCost 两个参赛方相距 d 个机位时的冲突代价；距离够远返回 0。
func pairCost(a, b seatPerson, d float64, gap int, w seatWeights) float64 {
	need := float64(gap+1) - seatTolerance
	if d >= need {
		return 0
	}
	c := 0.0
	if w.School > 0 && a.School != "" && a.School == b.School {
		c += w.School
	}
	if w.Class > 0 && a.Class != "" && a.School == b.School && a.Class == b.Class {
		c += w.Class
	}
	if w.Gender > 0 && a.Gender != "" && a.Gender == b.Gender {
		c += w.Gender
	}
	return c * (need - d + 1)
}

// distributeSeats 返回每个机位分到的参赛方下标（-1 表示空）。seats 已按填充顺序排列，长度 ≥ 需要的机位数。
func distributeSeats(seats []seatPoint, people []seatPerson, gap int, w seatWeights) []int {
	if gap < 1 {
		gap = 1
	}
	g := buildSeatGraph(seats, float64(gap+1))
	assign := make([]int, len(seats))
	for i := range assign {
		assign[i] = -1
	}

	// 按（学校, 班级, 性别, 区域）分组，同组的人可互换
	type group struct {
		key     seatPerson
		members []int
	}
	gIdx := map[seatPerson]int{}
	var groups []*group
	for i, p := range people {
		k := p
		if w.Class == 0 {
			k.Class = ""
		}
		if w.Gender == 0 {
			k.Gender = ""
		}
		gi, ok := gIdx[k]
		if !ok {
			gi = len(groups)
			gIdx[k] = gi
			groups = append(groups, &group{key: k})
		}
		groups[gi].members = append(groups[gi].members, i)
	}
	sort.SliceStable(groups, func(i, j int) bool { return len(groups[i].members) > len(groups[j].members) })

	seatCost := func(si int, p seatPerson) float64 {
		c := 0.0
		for k, nj := range g.nbr[si] {
			if t := assign[nj]; t >= 0 {
				c += pairCost(p, people[t], g.dist[si][k], gap, w)
			}
		}
		return c
	}

	// 每个区域需要的机位数：区域内按顺序取前 n 个
	need := map[int]int{}
	for _, p := range people {
		need[p.Pool]++
	}
	for si := range seats {
		pool := seats[si].Pool
		if need[pool] == 0 {
			continue
		}
		best, bestCost, bestLeft := -1, math.Inf(1), -1
		for gi, gr := range groups {
			if len(gr.members) == 0 || gr.key.Pool != pool {
				continue
			}
			c := seatCost(si, people[gr.members[0]])
			if c < bestCost || (c == bestCost && len(gr.members) > bestLeft) {
				best, bestCost, bestLeft = gi, c, len(gr.members)
			}
		}
		if best < 0 {
			continue
		}
		assign[si] = groups[best].members[0]
		groups[best].members = groups[best].members[1:]
		need[pool]--
	}

	// 互换改进
	cost := func(si int) float64 {
		if assign[si] < 0 {
			return 0
		}
		return seatCost(si, people[assign[si]])
	}
	for pass := 0; pass < 4; pass++ {
		improved := false
		for a := range seats {
			ca := cost(a)
			if ca == 0 {
				continue
			}
			for b := range seats {
				if a == b || seats[a].Pool != seats[b].Pool || assign[b] < 0 && assign[a] < 0 {
					continue
				}
				before := ca + cost(b)
				assign[a], assign[b] = assign[b], assign[a]
				after := cost(a) + cost(b)
				if after < before-1e-9 {
					improved = true
					ca = cost(a)
					if ca == 0 {
						break
					}
					continue
				}
				assign[a], assign[b] = assign[b], assign[a]
			}
		}
		if !improved {
			break
		}
	}
	return assign
}

// seatingMetrics 统计同校相邻（距离 < 1.75 个机位，含斜对角）对数与最小同校距离（机位）。
func seatingMetrics(seats []seatPoint, people []seatPerson, assign []int) (adjacent int, minDist float64) {
	g := buildSeatGraph(seats, 8)
	minDist = 0
	for i, nb := range g.nbr {
		if assign[i] < 0 || people[assign[i]].School == "" {
			continue
		}
		for k, j := range nb {
			if j <= i || assign[j] < 0 || people[assign[j]].School != people[assign[i]].School {
				continue
			}
			d := g.dist[i][k]
			if d < 2-seatTolerance {
				adjacent++
			}
			if minDist == 0 || d < minDist {
				minDist = d
			}
		}
	}
	return adjacent, math.Round(minDist*10) / 10
}

// normGender 把“男 / 女 / M / F / male / female”统一为 M / F。
func normGender(g string) string {
	switch g {
	case "男", "M", "m", "male", "Male", "MALE":
		return "M"
	case "女", "F", "f", "female", "Female", "FEMALE":
		return "F"
	}
	return g
}
