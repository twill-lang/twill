package ir

import "fmt"

// Fusion: grouping the graph into the kernels a backend launches one at a time.
//
// A kernel is one loop, and a value that is written and read inside the same
// loop is a local variable rather than a buffer. So the aim is to put as much as
// possible of the work over one shape into one loop. The rules:
//
//   - Elementwise nodes, broadcasts, and the reductions sum, mean and sum_to all
//     walk a shape from the first element to the last. Any set of them that walk
//     the same shape can share a loop, whether or not they read each other.
//   - Nothing can share a loop with a value it needs the finished result of. A
//     mean is not known until its loop ends, so x - mean(x) is two loops.
//   - A smaller operand is not computed inside a bigger loop, because that
//     computes it again for every element it is broadcast over. sigma * sqrt(T)
//     in a pricer with 200000 paths is one square root, not 200000.
//   - sum_axis and mean_axis walk their operand in their own order. They keep
//     their own kernel, and elementwise work that only they read moves into it.
//   - reshape, transpose and matmul are their own kernels and are materialised.
type RegionKind uint8

const (
	// RegionBuffer is a leaf: a param or a const. It is a buffer that already
	// exists and no kernel computes it.
	RegionBuffer RegionKind = iota
	// RegionLoop is one loop over Iter. It computes every node in Body per
	// element, writes the materialised ones, and accumulates the reductions.
	RegionLoop
	// RegionAxis is a reduction along one axis with its producers inside it. The
	// reduction is the last node of Body.
	RegionAxis
	// RegionStructural is a copy under an index remap.
	RegionStructural
	// RegionContract is a matmul.
	RegionContract
)

// Region is one kernel launch.
type Region struct {
	Kind RegionKind
	Body []Ref // every node computed inside, in dependency order
	// Iter is the shape the region's loop walks. For a reduction that is the
	// shape being reduced, not the shape of the result.
	Iter []int
}

// Plan is a whole graph cut into regions.
type Plan struct {
	Graph   *Graph
	Regions []Region
	// Owner maps a node to the region that computes it.
	Owner []int
	// Materialised reports whether a node needs a buffer at run time. This is
	// the number the whole design is aimed at: the count of false entries is the
	// count of intermediates that no longer exist.
	Materialised []bool
}

// FuseOff is the plan with no fusion at all: every node is its own region. It
// exists because the differential harness in stage 3 runs the same program at
// every fusion setting and compares, and a setting where nothing fuses is the
// control.
func FuseOff(g *Graph) *Plan {
	group := make([]int, len(g.Nodes))
	for i := range group {
		group[i] = i
	}
	return newPlan(g, group)
}

// Fuse gives every node a level and puts the nodes that agree on both level and
// loop shape in one loop.
//
// The level is the number of finished kernels a node has to wait for. An operand
// computed in the same loop costs nothing; any other operand costs one more than
// its own level. That makes the result legal without a separate check: a read
// that crosses from one kernel to another always goes up a level, so running
// kernels in level order runs every producer first, and there can be no cycle.
func Fuse(g *Graph) *Plan {
	type loop struct {
		level int
		shape string
	}
	loops := map[loop]int{}
	group := make([]int, len(g.Nodes))
	level := make([]int, len(g.Nodes))
	for i := range g.Nodes {
		n := &g.Nodes[i]
		group[i] = i
		shared := g.inLoop(Ref(i)) || n.Op == OpSum || n.Op == OpMean || n.Op == OpSumTo
		for _, in := range n.In {
			need := level[in] + 1
			if g.Nodes[in].Op.Class() == ClassLeaf || shared && g.localTo(in, i) {
				need = level[in]
			}
			level[i] = max(level[i], need)
		}
		if shared {
			k := loop{level[i], ShapeString(loopShape(g.iter(i)))}
			if first, ok := loops[k]; ok {
				group[i] = first
			} else {
				loops[k] = i
			}
		}
	}

	// Levels place a node as early as it can go. When everything that reads it
	// sits in one later loop, it is better computed there, as a local. Backwards,
	// so that a chain follows its last link.
	//
	// The move turns one buffer into a local, and turns each operand that was a
	// local into a buffer, so it is made only when at most one operand was.
	readers := g.readers()
	for i := len(g.Nodes) - 1; i >= 0; i-- {
		if !g.inLoop(Ref(i)) || len(readers[i]) == 0 {
			continue
		}
		to, ok := -1, true
		for _, r := range readers[i] {
			if r < 0 || !g.localTo(Ref(i), r) || to >= 0 && group[r] != to {
				ok = false
				break
			}
			to = group[r]
		}
		locals := map[Ref]bool{}
		for _, in := range g.Nodes[i].In {
			if group[in] == group[i] {
				locals[in] = true
			}
		}
		if ok && to != group[i] && len(locals) <= 1 {
			group[i], level[i] = to, level[readers[i][0]]
		}
	}
	return newPlan(g, group)
}

// inLoop reports whether a node has a value per element of its own shape that a
// loop over that shape can compute on the way past.
func (g *Graph) inLoop(r Ref) bool {
	op := g.Nodes[r].Op
	return op.Class() == ClassElementwise || op == OpBroadcastTo
}

// iter is the shape node i's loop walks.
func (g *Graph) iter(i int) []int {
	n := &g.Nodes[i]
	if n.Op.Class() == ClassReduction {
		return g.Nodes[n.In[0]].Shape
	}
	return n.Shape
}

// localTo reports whether reader i, if it ran in the same loop as r, could use
// r's current element: both walk the same shape in the same order.
func (g *Graph) localTo(r Ref, i int) bool {
	c := g.Nodes[i].Op.Class()
	return g.inLoop(r) && (g.inLoop(Ref(i)) || c == ClassReduction) &&
		shapeEqual(loopShape(g.Nodes[r].Shape), loopShape(g.iter(i)))
}

// loopShape drops leading ones. [1, 4] and [4] are the same walk.
func loopShape(s []int) []int {
	for len(s) > 0 && s[0] == 1 {
		s = s[1:]
	}
	return s
}

// readers lists the nodes that read each node, with -1 for a graph output. A
// node that reads a value twice is listed twice.
func (g *Graph) readers() [][]int {
	out := make([][]int, len(g.Nodes))
	for i, n := range g.Nodes {
		for _, r := range n.In {
			out[r] = append(out[r], i)
		}
	}
	for _, r := range g.Out {
		out[r] = append(out[r], -1)
	}
	return out
}

// newPlan turns a grouping into regions in an order they can run in.
func newPlan(g *Graph, group []int) *Plan {
	p := &Plan{Graph: g, Owner: make([]int, len(g.Nodes)), Materialised: make([]bool, len(g.Nodes))}
	readers := g.readers()
	body := map[int][]Ref{}
	for i := range g.Nodes {
		body[group[i]] = append(body[group[i]], Ref(i))
		// A buffer for everything except a per-element value whose readers are
		// all in its own loop. A value nobody reads keeps its buffer: the
		// backend computes every node it is given (docs/CODEGEN.md section 12).
		p.Materialised[i] = !g.inLoop(Ref(i)) || len(readers[i]) == 0
		for _, r := range readers[i] {
			if r < 0 || group[r] != group[i] {
				p.Materialised[i] = true
			}
		}
	}
	// A region runs once everything its body reads from outside has run. Regions
	// are visited in the order of their first node.
	done := map[int]bool{}
	var place func(k int)
	place = func(k int) {
		if done[k] {
			return
		}
		done[k] = true
		for _, r := range body[k] {
			for _, in := range g.Nodes[r].In {
				place(group[in])
			}
		}
		last := int(body[k][len(body[k])-1])
		reg := Region{Body: body[k], Iter: g.iter(last)}
		switch n := &g.Nodes[last]; {
		case n.Op.Class() == ClassLeaf:
			reg.Kind = RegionBuffer
		case n.Op.Class() == ClassContraction:
			reg.Kind = RegionContract
		case n.Op == OpSumAxis || n.Op == OpMeanAxis:
			reg.Kind = RegionAxis
		case n.Op.Class() == ClassStructural && n.Op != OpBroadcastTo:
			reg.Kind = RegionStructural
		default:
			reg.Kind = RegionLoop
		}
		for _, r := range body[k] {
			p.Owner[r] = len(p.Regions)
		}
		p.Regions = append(p.Regions, reg)
	}
	for i := range g.Nodes {
		place(group[i])
	}
	return p
}

// Stats summarises a plan. The interesting number is Eliminated: values the
// interpreter would have allocated a buffer for and the compiled version does
// not.
type Stats struct {
	Nodes        int
	Regions      int
	Kernels      int // regions that actually compute something
	Materialised int
	Eliminated   int
	Bytes        int // f64 bytes still allocated for intermediates
	BytesUnfused int
	// Evals is how many times the plan's kernels evaluate an elementwise node,
	// counting one per element. It is the work a plan does, where Bytes is the
	// memory it does it in.
	Evals int
}

// Stats measures a plan.
func (p *Plan) Stats() Stats {
	s := Stats{Nodes: len(p.Graph.Nodes), Regions: len(p.Regions)}
	for i, n := range p.Graph.Nodes {
		if n.Op.Class() == ClassLeaf {
			continue
		}
		s.BytesUnfused += 8 * Numel(n.Shape)
		if p.Materialised[i] {
			s.Materialised++
			s.Bytes += 8 * Numel(n.Shape)
		} else {
			s.Eliminated++
		}
	}
	for _, r := range p.Regions {
		if r.Kind != RegionBuffer {
			s.Kernels++
		}
		for _, n := range r.Body {
			if p.Graph.Nodes[n].Op.Class() == ClassElementwise {
				s.Evals += Numel(r.Iter)
			}
		}
	}
	return s
}

func (s Stats) String() string {
	return fmt.Sprintf("%d nodes, %d kernels, %d/%d intermediates materialised, %d eliminated, %d B vs %d B unfused",
		s.Nodes, s.Kernels, s.Materialised, s.Materialised+s.Eliminated, s.Eliminated, s.Bytes, s.BytesUnfused)
}
