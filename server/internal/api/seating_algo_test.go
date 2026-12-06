package api

import (
	"fmt"
	"testing"
)

func gridSeats(rows, cols int) []seatPoint {
	var out []seatPoint
	// 蛇形顺序，和真实机房编号一致
	for c := 0; c < cols; c++ {
		for r := 0; r < rows; r++ {
			rr := r
			if c%2 == 1 {
				rr = rows - 1 - r
			}
			out = append(out, seatPoint{Room: "R", X: float64(95 + c*118), Y: float64(125 + rr*88)})
		}
	}
	return out
}

func TestDistributeSeatsGap(t *testing.T) {
	seats := gridSeats(12, 11) // 132 个机位，横纵间距不同
	var people []seatPerson
	sizes := []int{40, 25, 18, 12, 10, 8, 6, 5}
	for si, n := range sizes {
		for i := 0; i < n; i++ {
			g := "M"
			if i%3 == 0 {
				g = "F"
			}
			people = append(people, seatPerson{School: fmt.Sprintf("S%d", si), Class: fmt.Sprintf("C%d", i%4), Gender: g})
		}
	}
	// 旧算法（按学校轮流插入）作为对照
	naive := make([]int, len(seats))
	for i := range naive {
		naive[i] = -1
	}
	{
		buckets := make([][]int, len(sizes))
		for i, p := range people {
			var k int
			fmt.Sscanf(p.School, "S%d", &k)
			buckets[k] = append(buckets[k], i)
		}
		pos := 0
		for added := true; added; {
			added = false
			for k := range buckets {
				if len(buckets[k]) > 0 {
					naive[pos] = buckets[k][0]
					buckets[k] = buckets[k][1:]
					pos++
					added = true
				}
			}
		}
	}
	nAdj, _ := seatingMetrics(seats, people, naive)

	assign := distributeSeats(seats[:len(people)], people, 1, seatWeights{School: 10})
	full := append(assign, make([]int, len(seats)-len(assign))...)
	for i := len(assign); i < len(full); i++ {
		full[i] = -1
	}
	adj, minD := seatingMetrics(seats, people, full)
	t.Logf("naive adjacent=%d, new adjacent=%d min=%.1f", nAdj, adj, minD)
	if adj >= nAdj {
		t.Fatalf("not better than naive: %d vs %d", adj, nAdj)
	}
	seen := map[int]bool{}
	for _, a := range assign {
		if a >= 0 {
			if seen[a] {
				t.Fatal("duplicate person")
			}
			seen[a] = true
		}
	}
	if len(seen) != len(people) {
		t.Fatalf("assigned %d of %d", len(seen), len(people))
	}

	// 隔 2 个机位：8 所学校各 8 人
	var even []seatPerson
	for i := 0; i < 64; i++ {
		even = append(even, seatPerson{School: fmt.Sprintf("E%d", i%8)})
	}
	within := func(assign []int, d float64) int {
		g := buildSeatGraph(seats[:64], d)
		n := 0
		for i, nb := range g.nbr {
			for _, j := range nb {
				if j > i && even[assign[i]].School == even[assign[j]].School {
					n++
				}
			}
		}
		return n
	}
	g1 := distributeSeats(seats[:64], even, 1, seatWeights{School: 10})
	g2 := distributeSeats(seats[:64], even, 2, seatWeights{School: 10})
	a1, a2 := within(g1, 2.75), within(g2, 2.75)
	adj2, _ := seatingMetrics(seats[:64], even, g2)
	t.Logf("pairs within 2 seats: gap1=%d gap2=%d; gap2 adjacent=%d", a1, a2, adj2)
	if a2 >= a1 || adj2 != 0 {
		t.Fatalf("gap 2 did not spread further")
	}
}
