package graph

import (
	"cmp"
	"math"
	"math/bits"
	"slices"

	"github.com/orchard-suite/caliper/internal/facts"
)

// exactParts is the most parts a cycle may hold for its cheapest cut to be
// proven the cheapest. It tries every order, and each part more doubles the
// work. A bigger cycle gets a good cut and says so.
const exactParts = 16

// Cycle is parts that each use all the others, straight or through more of
// them.
type Cycle struct {
	// Parts are in the order of their names.
	Parts []facts.ID
	// Cut is the cheapest set of edges to cut so that no cycle is left among
	// the parts, the cheapest edge first. What an edge costs is how many
	// links it holds. These are the edges that point up in the layers.
	Cut []Edge
	// Cheapest says no other cut costs less. It is false for a cycle too big
	// to try every order of.
	Cheapest bool
}

// Layers is the order of a graph's parts.
type Layers struct {
	// Of is the layer each part is in. A part in the first uses nothing here,
	// and any other sits one above the highest part it uses, but for the
	// edges that point up.
	Of map[facts.ID]int
	// Count is how many layers there are.
	Count int
	// Cycles are the graph's cycles, the biggest first.
	Cycles []Cycle
}

// Up answers every edge that points up: from a part to one in a higher
// layer. The layers are ordered so that these hold the fewest links.
func (l Layers) Up() []Edge {
	var up []Edge
	for _, c := range l.Cycles {
		up = append(up, c.Cut...)
	}
	return up
}

// Layers puts the parts in layers with the fewest links that point up. Only
// a link inside a cycle ever has to.
func (g *Graph) Layers() Layers {
	n := newNet(g)
	l := Layers{Of: map[facts.ID]int{}}
	cut := map[int]bool{}
	for _, group := range n.groups() {
		if len(group) == 1 {
			continue
		}
		slices.Sort(group)
		up, cheapest := n.cheapestCut(group)
		c := Cycle{Cheapest: cheapest}
		for _, i := range group {
			c.Parts = append(c.Parts, g.Parts[i])
		}
		for _, e := range up {
			cut[e] = true
			c.Cut = append(c.Cut, g.Edges[e])
		}
		slices.SortStableFunc(c.Cut, func(a, b Edge) int { return cmp.Compare(len(a.Links), len(b.Links)) })
		l.Cycles = append(l.Cycles, c)
	}
	slices.SortFunc(l.Cycles, func(a, b Cycle) int {
		return cmp.Or(cmp.Compare(len(b.Parts), len(a.Parts)), byName(a.Parts[0], b.Parts[0]))
	})
	for i, layer := range n.heights(cut) {
		l.Of[g.Parts[i]] = layer
		l.Count = max(l.Count, layer)
	}
	return l
}

// net is a graph by number, which is quicker to walk.
type net struct {
	from, to, cost []int   // of each edge
	out            [][]int // the edges each part starts
}

func newNet(g *Graph) *net {
	number := make(map[facts.ID]int, len(g.Parts))
	for i, id := range g.Parts {
		number[id] = i
	}
	n := &net{out: make([][]int, len(g.Parts))}
	for e, edge := range g.Edges {
		from := number[edge.From]
		n.from, n.to, n.cost = append(n.from, from), append(n.to, number[edge.To]), append(n.cost, len(edge.Links))
		n.out[from] = append(n.out[from], e)
	}
	return n
}

// groups splits the parts so that two are together when each uses the other,
// straight or through more (Tarjan's strongly connected components). A group
// comes after every group it uses. It keeps its own stack, since a chain of
// parts can be longer than one of calls should be.
func (n *net) groups() [][]int {
	const unseen = 0 // the first part seen is number one
	type step struct{ part, next int }
	seen, low := make([]int, len(n.out)), make([]int, len(n.out))
	open := make([]bool, len(n.out))
	var groups [][]int
	var pending []int
	count := 0
	for root := range n.out {
		if seen[root] != unseen {
			continue
		}
		walk := []step{{part: root}}
		for len(walk) > 0 {
			at := &walk[len(walk)-1]
			v := at.part
			if at.next == 0 {
				count++
				seen[v], low[v], open[v] = count, count, true
				pending = append(pending, v)
			}
			if at.next < len(n.out[v]) {
				w := n.to[n.out[v][at.next]]
				at.next++
				if seen[w] == unseen {
					walk = append(walk, step{part: w})
				} else if open[w] {
					low[v] = min(low[v], seen[w])
				}
				continue
			}
			walk = walk[:len(walk)-1]
			if len(walk) > 0 {
				up := walk[len(walk)-1].part
				low[up] = min(low[up], low[v])
			}
			if low[v] == seen[v] {
				first := slices.Index(pending, v)
				group := slices.Clone(pending[first:])
				pending = pending[:first]
				for _, w := range group {
					open[w] = false
				}
				groups = append(groups, group)
			}
		}
	}
	return groups
}

// cheapestCut answers the edges to cut so that no cycle is left in a group,
// and whether no cut costs less.
func (n *net) cheapestCut(group []int) ([]int, bool) {
	at := make(map[int]int, len(group)) // each part's place in the group
	for i, part := range group {
		at[part] = i
	}
	var inside []int
	for _, part := range group {
		for _, e := range n.out[part] {
			if _, in := at[n.to[e]]; in {
				inside = append(inside, e)
			}
		}
	}
	// uses[a] is what cutting each edge out of a costs, by the place of the
	// part it goes to.
	uses := make([]map[int]int, len(group))
	for i := range uses {
		uses[i] = map[int]int{}
	}
	for _, e := range inside {
		uses[at[n.from[e]]][at[n.to[e]]] = n.cost[e]
	}
	exact := len(group) <= exactParts
	order := goodOrder(uses)
	if exact {
		order = bestOrder(uses)
	}
	height := make([]int, len(group))
	for h, part := range order {
		height[part] = h
	}
	cut := map[int]bool{}
	for _, e := range inside {
		if height[at[n.from[e]]] < height[at[n.to[e]]] {
			cut[e] = true
		}
	}
	// An order that is only good may cut an edge no cycle needs cut.
	for _, e := range inside {
		if cut[e] && !n.reaches(n.to[e], n.from[e], cut, at) {
			delete(cut, e)
		}
	}
	return slices.DeleteFunc(inside, func(e int) bool { return !cut[e] }), exact
}

// reaches says one part of a group uses another through edges that are not
// cut.
func (n *net) reaches(from, to int, cut map[int]bool, group map[int]int) bool {
	seen := map[int]bool{from: true}
	for next := []int{from}; len(next) > 0; {
		v := next[len(next)-1]
		next = next[:len(next)-1]
		if v == to {
			return true
		}
		for _, e := range n.out[v] {
			w := n.to[e]
			if _, in := group[w]; in && !cut[e] && !seen[w] {
				seen[w] = true
				next = append(next, w)
			}
		}
	}
	return false
}

// bestOrder answers the parts of a group from the lowest up, in the order
// whose edges that point up cost the least. It works out the cheapest way to
// have each set of parts at the bottom, from the sets one part smaller.
func bestOrder(uses []map[int]int) []int {
	full := 1<<len(uses) - 1
	cost, last := make([]int, full+1), make([]int8, full+1)
	// users[v] are the parts that use v, and paid what each pays for it.
	users, paid := make([]int, len(uses)), make([][]int, len(uses))
	for v := range uses {
		paid[v] = make([]int, len(uses))
	}
	for u, to := range uses {
		for v, c := range to {
			users[v] |= 1 << u
			paid[v][u] = c
		}
	}
	for set := 1; set <= full; set++ {
		cost[set] = math.MaxInt
		for rest := set; rest != 0; rest &= rest - 1 {
			// v goes on top of the others: what is below it and uses it points up.
			v := bits.TrailingZeros(uint(rest))
			below := set &^ (1 << v)
			c := cost[below]
			for up := below & users[v]; up != 0; up &= up - 1 {
				c += paid[v][bits.TrailingZeros(uint(up))]
			}
			if c < cost[set] {
				cost[set], last[set] = c, int8(v)
			}
		}
	}
	order := make([]int, len(uses))
	for i, set := len(order)-1, full; i >= 0; i-- {
		order[i] = int(last[set])
		set &^= 1 << order[i]
	}
	return order
}

// goodOrder is bestOrder for a group too big to try every order of. It takes
// the part that costs least to put next, as Eades, Lin, and Smyth do, then
// moves one part at a time to its best place while that costs less.
func goodOrder(uses []map[int]int) []int {
	size := len(uses)
	usedBy := make([]map[int]int, size)
	for i := range usedBy {
		usedBy[i] = map[int]int{}
	}
	out, in := make([]int, size), make([]int, size) // what is left of each
	for u, to := range uses {
		for v, c := range to {
			usedBy[v][u] = c
			out[u] += c
			in[v] += c
		}
	}
	placed := make([]bool, size)
	var bottom, top []int
	for range size {
		pick, low := -1, false
		for v := range size {
			if placed[v] {
				continue
			}
			switch {
			case out[v] == 0:
				pick, low = v, true
			case in[v] == 0:
				pick, low = v, false
			case pick < 0 || out[v]-in[v] < out[pick]-in[pick]:
				pick, low = v, true
				continue
			default:
				continue
			}
			break
		}
		placed[pick] = true
		if low {
			bottom = append(bottom, pick)
		} else {
			top = append(top, pick)
		}
		for v, c := range uses[pick] {
			in[v] -= c
		}
		for u, c := range usedBy[pick] {
			out[u] -= c
		}
	}
	slices.Reverse(top)
	order := append(bottom, top...)
	for moved := true; moved; {
		moved = false
		for part := range size {
			moved = sift(order, part, uses[part], usedBy[part]) || moved
		}
	}
	return order
}

// sift moves one part to where it costs least, and says whether that costs
// less than where it was.
func sift(order []int, part int, uses, usedBy map[int]int) bool {
	was := slices.Index(order, part)
	best, saved := was, 0
	// Passing a part on the way up turns what it uses of this one up, and
	// what this one uses of it down. The way down is the other way about.
	change := 0
	for i := was + 1; i < len(order); i++ {
		change += usedBy[order[i]] - uses[order[i]]
		if -change > saved {
			best, saved = i, -change
		}
	}
	change = 0
	for i := was - 1; i >= 0; i-- {
		change += uses[order[i]] - usedBy[order[i]]
		if -change > saved {
			best, saved = i, -change
		}
	}
	if saved == 0 {
		return false
	}
	shift(order, was, best)
	return true
}

// shift takes the part at one place and puts it at another.
func shift(order []int, from, to int) {
	part := order[from]
	if from < to {
		copy(order[from:to], order[from+1:to+1])
	} else {
		copy(order[to+1:from+1], order[to:from])
	}
	order[to] = part
}

// heights answers each part's layer, from one up, with the cut edges out.
func (n *net) heights(cut map[int]bool) []int {
	left := make([]int, len(n.out)) // how many uses of each are not placed yet
	users := make([][]int, len(n.out))
	for e, v := range n.from {
		if !cut[e] {
			left[v]++
			users[n.to[e]] = append(users[n.to[e]], v)
		}
	}
	height := make([]int, len(n.out))
	var ready []int
	for v := range left {
		if left[v] == 0 {
			height[v] = 1
			ready = append(ready, v)
		}
	}
	for len(ready) > 0 {
		v := ready[len(ready)-1]
		ready = ready[:len(ready)-1]
		for _, u := range users[v] {
			height[u] = max(height[u], height[v]+1)
			if left[u]--; left[u] == 0 {
				ready = append(ready, u)
			}
		}
	}
	return height
}
