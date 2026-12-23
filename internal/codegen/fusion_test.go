package codegen_test

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/twill-lang/twill/internal/codegen"
	"github.com/twill-lang/twill/internal/ir"
	"github.com/twill-lang/twill/internal/tensor"
)

// checkPlan holds a plan to the rules that make running it region by region
// give the graph's answer. It looks at the plan alone, so it needs no C compiler
// and runs on every machine.
func checkPlan(p *ir.Plan) error {
	g := p.Graph
	ran := make([]int, len(g.Nodes)) // the region a node ran in, plus one
	for ri, r := range p.Regions {
		size := ir.Numel(r.Iter)
		for _, x := range r.Body {
			n := &g.Nodes[x]
			if ran[x] != 0 {
				return fmt.Errorf("%%%d is computed twice", x)
			}
			for _, in := range n.In {
				switch {
				case ran[in] == 0:
					return fmt.Errorf("region %d: %%%d reads %%%d before it is computed", ri, x, in)
				case ran[in] == ri+1 && g.Nodes[in].Op.Class() == ir.ClassReduction:
					return fmt.Errorf("region %d: %%%d reads %%%d, a reduction the same loop has not finished", ri, x, in)
				case ran[in] == ri+1 && ir.Numel(g.Nodes[in].Shape) != size:
					return fmt.Errorf("region %d: %%%d reads %%%d, which has another size than the loop", ri, x, in)
				case ran[in] != ri+1 && !p.Materialised[in]:
					return fmt.Errorf("region %d: %%%d reads %%%d, which has no buffer", ri, x, in)
				}
			}
			ran[x] = ri + 1
		}
	}
	for i := range g.Nodes {
		if ran[i] == 0 {
			return fmt.Errorf("%%%d is never computed", i)
		}
	}
	for _, r := range g.Out {
		if !p.Materialised[r] {
			return fmt.Errorf("output %%%d has no buffer", r)
		}
	}
	return nil
}

// Every plan is legal, does exactly the unfused amount of elementwise work, and
// never needs more memory. Random graphs and their gradients.
func TestFusionPlansAreLegalAndRepeatNoWork(t *testing.T) {
	r := rand.New(rand.NewSource(23))
	var graphs, loops, unfused int
	for i := 0; i < 5000; i++ {
		p, err := generate(r, 6+r.Intn(30))
		if err != nil {
			continue
		}
		for _, g := range withGrad(p.g) {
			off, on := ir.FuseOff(g), ir.Fuse(g)
			for _, plan := range []*ir.Plan{off, on} {
				if err := checkPlan(plan); err != nil {
					t.Fatalf("program %d: %v\n%s", i, err, g)
				}
			}
			a, b := off.Stats(), on.Stats()
			if a.Evals != b.Evals {
				t.Fatalf("program %d: %d evaluations fused, %d unfused\n%s", i, b.Evals, a.Evals, g)
			}
			if b.Bytes > a.Bytes || b.Kernels > a.Kernels {
				t.Fatalf("program %d: fused %s, unfused %s", i, b, a)
			}
			graphs, loops, unfused = graphs+1, loops+b.Kernels, unfused+a.Kernels
		}
	}
	t.Logf("%d graphs: %d kernels unfused, %d fused", graphs, unfused, loops)
}

func withGrad(g *ir.Graph) []*ir.Graph {
	if gg, err := ir.Grad(g); err == nil {
		return []*ir.Graph{g, gg}
	}
	return []*ir.Graph{g}
}

// The sizes at which the emitted loops change shape: a split loop works in
// blocks of 256, and a sum adds in blocks of 4096 from 8192 elements up.
var loopSizes = []int{2, 255, 256, 257, 511, 4096, 4097, 8191, 8192, 8193, 12289}

// TestDifferentialLoops is the test the fused loops are judged by. The programs
// are random, over vectors of the sizes above, and each one and its gradient is
// compiled with and without fusion. The two must agree on every bit of every
// output. An unfused graph without a transcendental must also agree on every bit
// with internal/tensor, which shares no code with the backend.
func TestDifferentialLoops(t *testing.T) {
	requireBackend(t)
	programs := 1000
	if testing.Short() {
		programs = 150
	}
	r := rand.New(rand.NewSource(41))
	var graphs, exact, values, split int
	for i := 0; i < programs; i++ {
		n := loopSizes[i%len(loopSizes)]
		p, err := generateOver(r, 5+r.Intn(20), [][]int{{}, {n}, {n}, {1, n}, {1}, {3, 1}, {3, n}})
		if err != nil {
			t.Fatal(err)
		}
		for k, g := range withGrad(p.g) {
			args := p.args
			if k == 1 {
				for _, o := range p.g.Out {
					s := p.g.Nodes[o].Shape
					args = append(args[:len(args):len(args)], tensor.New(rampN(ir.Numel(s), 1e-3), s))
				}
			}
			off, on := runBoth(t, g, args, &split)
			for j := range off {
				if at := firstDiff(on[j].Data, off[j].Data); at >= 0 {
					t.Fatalf("program %d, output %d, element %d: fused %x, unfused %x\n%s",
						i, j, at, on[j].Data[at], off[j].Data[at], g)
				}
				values += len(off[j].Data)
			}
			graphs++
			if p.inexact {
				continue
			}
			want, err := ir.Eval(g, args)
			if err != nil {
				t.Fatal(err)
			}
			for j := range want {
				if at := firstDiff(on[j].Data, want[j].Data); at >= 0 {
					t.Fatalf("program %d, output %d, element %d: compiled %x, interpreter %x\n%s",
						i, j, at, on[j].Data[at], want[j].Data[at], g)
				}
			}
			exact++
		}
	}
	t.Logf("%d graphs, %d output values: fused and unfused bit-identical", graphs, values)
	t.Logf("%d of them without a transcendental: also bit-identical to the interpreter", exact)
	t.Logf("%d of them had a loop split at a libm call", split)
	if exact == 0 || split == 0 {
		t.Fatal("the generator missed a case this test exists for")
	}
}

func runBoth(t *testing.T, g *ir.Graph, args []*tensor.Tensor, split *int) (off, on []*tensor.Tensor) {
	t.Helper()
	for _, fuse := range []bool{false, true} {
		prog, err := codegen.Compile(g, codegen.Options{Fuse: fuse})
		if err != nil {
			t.Fatalf("fuse=%v: %v\n%s", fuse, err, g)
		}
		out, err := prog.Run(args)
		prog.Close()
		if err != nil {
			t.Fatalf("fuse=%v: %v\n%s", fuse, err, g)
		}
		if fuse {
			on = out
			if src, _, _ := codegen.Emit(prog.Plan()); strings.Contains(src, "long long b = ") {
				*split++
			}
		} else {
			off = out
		}
	}
	return off, on
}

// firstDiff compares bits, so it tells zero from negative zero. Any NaN equals
// any other: which payload survives an addition of two of them is up to the
// order the C compiler puts the operands in.
func firstDiff(a, b []float64) int {
	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) && !(math.IsNaN(a[i]) && math.IsNaN(b[i])) {
			return i
		}
	}
	return -1
}

// More values cross between stages than a split loop may keep on the stack, so
// the loop has to fall back to the plain form and still be right.
func TestALoopWithTooManyCrossingValues(t *testing.T) {
	requireBackend(t)
	b := ir.NewBuilder()
	x := b.Param("x", []int{600})
	acc := x
	var parts []ir.Ref
	for i := 0; i < 300; i++ {
		parts = append(parts, b.Binary(ir.OpMul, x, b.Scalar(float64(i)*0.01)))
	}
	for _, p := range parts {
		acc = b.Binary(ir.OpAdd, acc, b.Unary(ir.OpSin, p))
	}
	b.Output(acc)
	g, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	split := 0
	off, on := runBoth(t, g, []*tensor.Tensor{tensor.New(ramp(600, 0.01), []int{600})}, &split)
	if split != 0 {
		t.Error("the loop was split")
	}
	if at := firstDiff(on[0].Data, off[0].Data); at >= 0 {
		t.Errorf("element %d: fused %x, unfused %x", at, on[0].Data[at], off[0].Data[at])
	}
}

// The selections are written with masks. The values that a mask could get wrong
// are the ones that are not ordinary numbers.
func TestSelectionsOnSpecialValues(t *testing.T) {
	requireBackend(t)
	inf, nan, negZero := math.Inf(1), math.NaN(), math.Copysign(0, -1)
	vals := []float64{0, negZero, 1, -1, inf, -inf, nan, 5e-324, -5e-324, math.MaxFloat64}
	var xs, ys []float64
	for _, a := range vals {
		for _, c := range vals {
			xs, ys = append(xs, a), append(ys, c)
		}
	}
	n := len(xs)
	b := ir.NewBuilder()
	x, y := b.Param("x", []int{n}), b.Param("y", []int{n})
	for op := ir.OpAdd; op <= ir.OpNe; op++ {
		if op != ir.OpMod {
			b.Output(b.Binary(op, x, y))
		}
	}
	b.Output(b.Unary(ir.OpRelu, x))
	b.Output(b.Clip(x, -1, 1))
	b.Output(b.Where(x, y, x))
	g, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	args := []*tensor.Tensor{tensor.New(xs, []int{n}), tensor.New(ys, []int{n})}
	want, err := ir.Eval(g, args)
	if err != nil {
		t.Fatal(err)
	}
	got, err := compile(t, g, true).Run(args)
	if err != nil {
		t.Fatal(err)
	}
	for k := range want {
		if at := firstDiff(got[k].Data, want[k].Data); at >= 0 {
			t.Errorf("%s(%v, %v): compiled %v, interpreter %v", g.Nodes[g.Out[k]].Op,
				xs[at], ys[at], got[k].Data[at], want[k].Data[at])
		}
	}
}
