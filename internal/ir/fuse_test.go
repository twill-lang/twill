package ir_test

import (
	"testing"

	"github.com/twill-lang/twill/internal/ir"
)

func finish(t *testing.T, b *ir.Builder) *ir.Graph {
	t.Helper()
	g, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func kernels(p *ir.Plan) int { return p.Stats().Kernels }

// v is read three times, always in the loop that computes it.
func TestAValueReadSeveralTimesInOneLoopIsALocal(t *testing.T) {
	b := ir.NewBuilder()
	v := b.Unary(ir.OpExp, b.Param("x", []int{100}))
	b.Output(b.Sum(b.Binary(ir.OpAdd, b.Binary(ir.OpMul, v, v), v)))
	p := ir.Fuse(finish(t, b))
	if kernels(p) != 1 || p.Materialised[v] {
		t.Errorf("want one kernel and no buffer for %%%d, got %s", v, p.Stats())
	}
}

// Two reductions and a map over the same shape, none reading another.
func TestUnrelatedWorkOverOneShapeSharesALoop(t *testing.T) {
	b := ir.NewBuilder()
	x, y := b.Param("x", []int{100}), b.Param("y", []int{100})
	b.Output(b.Sum(x))
	b.Output(b.Mean(b.Unary(ir.OpNeg, y)))
	b.Output(b.Unary(ir.OpSquare, x))
	if p := ir.Fuse(finish(t, b)); kernels(p) != 1 {
		t.Errorf("want one kernel, got %s", p.Stats())
	}
}

// The mean is known only when its loop has ended.
func TestAFinishedReductionSplitsTheLoop(t *testing.T) {
	b := ir.NewBuilder()
	x := b.Param("x", []int{100})
	m := b.Mean(x)
	d := b.Binary(ir.OpSub, x, m)
	b.Output(d)
	p := ir.Fuse(finish(t, b))
	if p.Owner[m] >= p.Owner[d] {
		t.Errorf("x - mean(x) runs in region %d and the mean in region %d", p.Owner[d], p.Owner[m])
	}
}

// The square root is one number, however long the vector it scales.
func TestAScalarIsNotRecomputedPerElement(t *testing.T) {
	const n = 1000
	b := ir.NewBuilder()
	x, s := b.Param("x", []int{n}), b.Param("s", []int{})
	b.Output(b.Sum(b.Binary(ir.OpMul, b.Unary(ir.OpSqrt, s), x)))
	if got := ir.Fuse(finish(t, b)).Stats().Evals; got != n+1 {
		t.Errorf("%d evaluations, want %d", got, n+1)
	}
}

// e could run in the first loop, with the sum. Its only reader is in the second,
// because it waits for the sum, so e belongs there and needs no buffer.
func TestAValueMovesToItsOnlyLoop(t *testing.T) {
	b := ir.NewBuilder()
	x := b.Param("x", []int{100})
	e := b.Unary(ir.OpExp, x)
	b.Output(b.Binary(ir.OpMul, e, b.Sum(x)))
	if p := ir.Fuse(finish(t, b)); p.Materialised[e] {
		t.Errorf("exp(x) was given a buffer: %s", p.Stats())
	}
}

// A value nobody reads is still computed, and has a buffer to show for it.
func TestAnUnreadValueKeepsItsBuffer(t *testing.T) {
	b := ir.NewBuilder()
	x := b.Param("x", []int{100})
	dead := b.Unary(ir.OpLog, x)
	b.Output(b.Unary(ir.OpExp, x))
	if p := ir.Fuse(finish(t, b)); !p.Materialised[dead] {
		t.Error("an unread value lost its buffer")
	}
}
