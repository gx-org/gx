package surrogates

import (
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/algexpr"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type stubBound struct {
	engine.NumericalElement
	id      string
	typ     ir.Type
	expr    ir.Expr
	algErr  error
	exprErr error
	gotSrc  ast.Expr
}

func (b *stubBound) Type() ir.Type {
	if b.typ != nil {
		return b.typ
	}
	return ir.IntType()
}

func (b *stubBound) SourceString(*ir.File) string {
	return b.id
}

func (b *stubBound) Expr(_ ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	b.gotSrc = src
	if b.exprErr != nil {
		return nil, b.exprErr
	}
	if b.expr != nil {
		return []ir.Expr{b.expr}, nil
	}
	return []ir.Expr{irhelper.IntNumberAs(0, ir.IntType())}, nil
}

func (b *stubBound) AlgExpr(ir.Evaluator) (cmp.Expr, error) {
	if b.algErr != nil {
		return nil, b.algErr
	}
	return algexpr.NewSymbFrom(b, func(other ir.Element) bool {
		otherB, ok := other.(*stubBound)
		return ok && b.id == otherB.id
	}, irhelper.IntNumberAs(0, ir.IntType())), nil
}

type nonCanonicalBound struct {
	engine.NumericalElement
}

func (*nonCanonicalBound) Type() ir.Type { return ir.IntType() }

type otherKey struct{}

func (otherKey) Same(storepath.Key) bool { return false }

func newTestEnv() *engine.Env {
	return engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, nil)
}

func newTestSlice(name string) *slice {
	return newSliceType(storepath.NewVar(&ir.VarExpr{VName: &ast.Ident{Name: name}}), ir.IntSliceType())
}

func newTest2DSlice(name string) *slice {
	return newSliceType(storepath.NewVar(&ir.VarExpr{VName: &ast.Ident{Name: name}}), irhelper.SliceType(ir.TypeExpr(nil, ir.IntType()), 2))
}

func mustComparable(t *testing.T, id string) cmp.Comparable {
	t.Helper()
	expr, err := (&stubBound{id: id}).AlgExpr(nil)
	if err != nil {
		t.Fatalf("AlgExpr(%q) error = %v", id, err)
	}
	sim, err := expr.Simplify(nil)
	if err != nil {
		t.Fatalf("Simplify(%q) error = %v", id, err)
	}
	return sim
}

func TestComparableKeySame(t *testing.T) {
	k1 := comparableKey{val: mustComparable(t, "1")}
	k1Copy := comparableKey{val: mustComparable(t, "1")}
	k2 := comparableKey{val: mustComparable(t, "2")}

	if !k1.Same(k1Copy) {
		t.Errorf("k1.Same(k1Copy) = false, want true")
	}
	if k1.Same(k2) {
		t.Errorf("k1.Same(k2) = true, want false")
	}
	if k1.Same(otherKey{}) {
		t.Errorf("k1.Same(otherKey{}) = true, want false")
	}
}

func TestSliceEmptyAxes(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()
	for _, axes := range [][]engine.SliceAxis{nil, {}} {
		if _, err := s.Slice(env, &ir.SliceExpr{}, axes, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "no axes") {
			t.Errorf("Slice(axes=%v) error = %v, want no axes", axes, err)
		}
	}
}

func TestSliceAndIndexForwardsBoundASTSrc(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()

	idxAST := &ast.BasicLit{Value: "0"}
	idxStub := &stubBound{id: "0"}
	if _, err := s.SliceAt(env, &ir.IndexExpr{Src: &ast.IndexExpr{}, Index: &ir.NumberInt{Src: idxAST}, Typ: ir.IntType()}, idxStub, ir.IntType()); err != nil {
		t.Fatalf("SliceAt() unexpected error: %v", err)
	}
	if idxStub.gotSrc != idxAST {
		t.Errorf("SliceAt forwarded src %p, want %p", idxStub.gotSrc, idxAST)
	}

	lowAST := &ast.BasicLit{Value: "1"}
	highAST := &ast.BasicLit{Value: "3"}
	strideAST := &ast.BasicLit{Value: "2"}
	lowStub := &stubBound{id: "1"}
	highStub := &stubBound{id: "3"}
	strideStub := &stubBound{id: "2"}
	sliceExpr := &ir.SliceExpr{
		Src: &ast.SliceExpr{Slice3: true},
		Axes: []ir.SliceAxis{{
			Low:    &ir.NumberInt{Src: lowAST},
			High:   &ir.NumberInt{Src: highAST},
			Stride: &ir.NumberInt{Src: strideAST},
		}},
		Typ: ir.IntSliceType(),
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{Low: lowStub, High: highStub, Stride: strideStub}}, ir.IntSliceType()); err != nil {
		t.Fatalf("Slice() unexpected error: %v", err)
	}
	if lowStub.gotSrc != lowAST {
		t.Errorf("Slice low forwarded src %p, want %p", lowStub.gotSrc, lowAST)
	}
	if highStub.gotSrc != highAST {
		t.Errorf("Slice high forwarded src %p, want %p", highStub.gotSrc, highAST)
	}
	if strideStub.gotSrc != strideAST {
		t.Errorf("Slice stride forwarded src %p, want %p", strideStub.gotSrc, strideAST)
	}
}

func TestSliceAndIndexFallbackUnique(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()

	unknownBound := &stubBound{id: "u", typ: ir.UnknownType()}
	nonCanonBound := &nonCanonicalBound{}

	idxExpr := &ir.IndexExpr{Src: &ast.IndexExpr{}, Typ: ir.IntType()}
	for _, bound := range []engine.NumericalElement{unknownBound, nonCanonBound} {
		el1, err := s.SliceAt(env, idxExpr, bound, ir.IntType())
		if err != nil {
			t.Fatalf("SliceAt() unexpected error: %v", err)
		}
		el2, err := s.SliceAt(env, idxExpr, bound, ir.IntType())
		if err != nil {
			t.Fatalf("SliceAt() unexpected error: %v", err)
		}
		if el1.(*array).path.Same(el2.(*array).path) {
			t.Errorf("SliceAt fallback paths unexpectedly matched for %v", bound)
		}
	}

	sliceExpr := &ir.SliceExpr{Src: &ast.SliceExpr{}, Axes: []ir.SliceAxis{{}}, Typ: ir.IntSliceType()}
	for _, axes := range [][]engine.SliceAxis{
		{{Low: unknownBound}},
		{{High: unknownBound}},
		{{Stride: unknownBound}},
		{{Low: nonCanonBound}},
		{{High: nonCanonBound}},
		{{Stride: nonCanonBound}},
	} {
		el1, err := s.Slice(env, sliceExpr, axes, ir.IntSliceType())
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		el2, err := s.Slice(env, sliceExpr, axes, ir.IntSliceType())
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		if el1.(*slice).path.Same(el2.(*slice).path) {
			t.Errorf("Slice fallback paths unexpectedly matched for axes %+v", axes)
		}
	}
}

func TestSliceAndIndexExprErrors(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()
	badExpr := &stubBound{id: "badExpr", exprErr: errors.New("expr boom")}
	badAlg := &stubBound{id: "badAlg", algErr: errors.New("alg boom")}

	if _, err := s.SliceAt(env, &ir.IndexExpr{Src: &ast.IndexExpr{}, Typ: ir.IntType()}, badExpr, ir.IntType()); err == nil || !strings.Contains(err.Error(), "expr boom") {
		t.Errorf("SliceAt(exprErr) error = %v, want expr boom", err)
	}
	if _, err := s.SliceAt(env, &ir.IndexExpr{Src: &ast.IndexExpr{}, Typ: ir.IntType()}, badAlg, ir.IntType()); err == nil || !strings.Contains(err.Error(), "alg boom") {
		t.Errorf("SliceAt(algErr) error = %v, want alg boom", err)
	}
	sliceExpr := &ir.SliceExpr{Src: &ast.SliceExpr{}, Axes: []ir.SliceAxis{{}}, Typ: ir.IntSliceType()}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{Low: badExpr}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "expr boom") {
		t.Errorf("Slice(low=badExpr) error = %v, want expr boom", err)
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{High: badExpr}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "expr boom") {
		t.Errorf("Slice(high=badExpr) error = %v, want expr boom", err)
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{Stride: badExpr}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "expr boom") {
		t.Errorf("Slice(stride=badExpr) error = %v, want expr boom", err)
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{Low: badAlg}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "alg boom") {
		t.Errorf("Slice(low=badAlg) error = %v, want alg boom", err)
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{High: badAlg}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "alg boom") {
		t.Errorf("Slice(high=badAlg) error = %v, want alg boom", err)
	}
	if _, err := s.Slice(env, sliceExpr, []engine.SliceAxis{{Stride: badAlg}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "alg boom") {
		t.Errorf("Slice(stride=badAlg) error = %v, want alg boom", err)
	}
}

func TestSliceAndIndexUseConcretizedType(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()
	tParam := ir.NewGenericTypeParam(&ir.Field{Name: &ast.Ident{Name: "T"}})
	tSlice := irhelper.SliceType(ir.TypeExpr(nil, tParam), 1)
	unconcretizedIdx := &ir.IndexExpr{Src: &ast.IndexExpr{}, Typ: tParam}
	unconcretizedSlice := &ir.SliceExpr{Src: &ast.SliceExpr{}, Axes: []ir.SliceAxis{{}}, Typ: tSlice}

	for _, bound := range []engine.NumericalElement{
		&stubBound{id: "0"},
		&stubBound{id: "u", typ: ir.UnknownType()},
	} {
		idxEl, err := s.SliceAt(env, unconcretizedIdx, bound, ir.IntType())
		if err != nil {
			t.Fatalf("SliceAt(%v) unexpected error: %v", bound, err)
		}
		if got := idxEl.(*array).path.Expr().Type(); got != ir.IntType() {
			t.Errorf("SliceAt(%v).path.Expr().Type() = %v, want %v", bound, got, ir.IntType())
		}

		sliceEl, err := s.Slice(env, unconcretizedSlice, []engine.SliceAxis{{Low: bound}}, ir.IntSliceType())
		if err != nil {
			t.Fatalf("Slice(%v) unexpected error: %v", bound, err)
		}
		if got := sliceEl.(*slice).path.Expr().Type(); got != ir.IntSliceType() {
			t.Errorf("Slice(%v).path.Expr().Type() = %v, want %v", bound, got, ir.IntSliceType())
		}
	}
}

func TestSliceStridePath(t *testing.T) {
	s := newTestSlice("S")
	env := newTestEnv()
	staleSlice3 := &ir.SliceExpr{
		Src:  &ast.SliceExpr{Max: &ast.Ident{Name: "K"}, Slice3: true},
		Axes: []ir.SliceAxis{{}},
		Typ:  ir.IntSliceType(),
	}
	plainSlice := &ir.SliceExpr{Src: &ast.SliceExpr{}, Axes: []ir.SliceAxis{{}}, Typ: ir.IntSliceType()}

	stride2 := &stubBound{id: "2", expr: irhelper.IntNumberAs(2, ir.IntType())}
	stride2Copy := &stubBound{id: "2", expr: irhelper.IntNumberAs(2, ir.IntType())}
	stride3 := &stubBound{id: "3", expr: irhelper.IntNumberAs(3, ir.IntType())}

	mustSlice := func(expr *ir.SliceExpr, stride engine.NumericalElement) *slice {
		t.Helper()
		el, err := s.Slice(env, expr, []engine.SliceAxis{{Stride: stride}}, ir.IntSliceType())
		if err != nil {
			t.Fatalf("Slice(stride=%v) unexpected error: %v", stride, err)
		}
		return el.(*slice)
	}

	s2a := mustSlice(staleSlice3, stride2)
	s2b := mustSlice(plainSlice, stride2Copy)
	s3 := mustSlice(staleSlice3, stride3)
	sPlain := mustSlice(plainSlice, nil)
	sOmitted := mustSlice(staleSlice3, nil)

	if !s2a.path.Same(s2b.path) {
		t.Errorf("s2a.path.Same(s2b.path) = false, want true")
	}
	if s2a.path.Same(s3.path) {
		t.Errorf("s2a.path.Same(s3.path) = true, want false")
	}
	if s2a.path.Same(sPlain.path) {
		t.Errorf("s2a.path.Same(sPlain.path) = true, want false")
	}
	if got, want := s2a.SourceString(nil), "S[::2]"; got != want {
		t.Errorf("s2a.SourceString(nil) = %q, want %q", got, want)
	}
	if got, want := sOmitted.SourceString(nil), "S[::]"; got != want {
		t.Errorf("sOmitted.SourceString(nil) = %q, want %q", got, want)
	}
}

func TestSliceMultiAxisForwardsBoundASTSrcAndPaths(t *testing.T) {
	s := newTest2DSlice("S")
	env := newTestEnv()
	typ2D := irhelper.SliceType(ir.TypeExpr(nil, ir.IntType()), 2)

	low0AST := &ast.BasicLit{Value: "0"}
	high0AST := &ast.BasicLit{Value: "2"}
	stride0AST := &ast.BasicLit{Value: "1"}
	low1AST := &ast.BasicLit{Value: "1"}
	high1AST := &ast.BasicLit{Value: "3"}
	stride1AST := &ast.BasicLit{Value: "2"}

	low0Stub := &stubBound{id: "0", expr: irhelper.IntNumberAs(0, ir.IntType())}
	high0Stub := &stubBound{id: "2", expr: irhelper.IntNumberAs(2, ir.IntType())}
	stride0Stub := &stubBound{id: "1", expr: irhelper.IntNumberAs(1, ir.IntType())}
	low1Stub := &stubBound{id: "1", expr: irhelper.IntNumberAs(1, ir.IntType())}
	high1Stub := &stubBound{id: "3", expr: irhelper.IntNumberAs(3, ir.IntType())}
	stride1Stub := &stubBound{id: "2", expr: irhelper.IntNumberAs(2, ir.IntType())}

	sliceExpr := &ir.SliceExpr{
		Src: &ast.SliceExpr{Slice3: true},
		Axes: []ir.SliceAxis{
			{
				Src:    &ast.SliceExpr{Slice3: true},
				Low:    &ir.NumberInt{Src: low0AST},
				High:   &ir.NumberInt{Src: high0AST},
				Stride: &ir.NumberInt{Src: stride0AST},
			},
			{
				Src:    &ast.SliceExpr{Slice3: true},
				Low:    &ir.NumberInt{Src: low1AST},
				High:   &ir.NumberInt{Src: high1AST},
				Stride: &ir.NumberInt{Src: stride1AST},
			},
		},
		Typ: typ2D,
	}

	el, err := s.Slice(env, sliceExpr, []engine.SliceAxis{
		{Low: low0Stub, High: high0Stub, Stride: stride0Stub},
		{Low: low1Stub, High: high1Stub, Stride: stride1Stub},
	}, typ2D)
	if err != nil {
		t.Fatalf("Slice() unexpected error: %v", err)
	}
	if low0Stub.gotSrc != low0AST || high0Stub.gotSrc != high0AST || stride0Stub.gotSrc != stride0AST {
		t.Errorf("axis 0 forwarded AST srcs (%p, %p, %p), want (%p, %p, %p)",
			low0Stub.gotSrc, high0Stub.gotSrc, stride0Stub.gotSrc, low0AST, high0AST, stride0AST)
	}
	if low1Stub.gotSrc != low1AST || high1Stub.gotSrc != high1AST || stride1Stub.gotSrc != stride1AST {
		t.Errorf("axis 1 forwarded AST srcs (%p, %p, %p), want (%p, %p, %p)",
			low1Stub.gotSrc, high1Stub.gotSrc, stride1Stub.gotSrc, low1AST, high1AST, stride1AST)
	}
	if got, want := el.(*slice).SourceString(nil), "S[0:2:1][1:3:2]"; got != want {
		t.Errorf("SourceString(nil) = %q, want %q", got, want)
	}

	omittedStrideAxis1Expr := &ir.SliceExpr{
		Src: &ast.SliceExpr{Slice3: true},
		Axes: []ir.SliceAxis{
			{Src: &ast.SliceExpr{Slice3: false}},
			{Src: &ast.SliceExpr{Slice3: true}},
		},
		Typ: typ2D,
	}
	elSameA, err := s.Slice(env, omittedStrideAxis1Expr, []engine.SliceAxis{
		{Low: low0Stub, High: high0Stub},
		{Low: low1Stub, High: high1Stub},
	}, typ2D)
	if err != nil {
		t.Fatalf("Slice() unexpected error: %v", err)
	}
	if got, want := elSameA.(*slice).SourceString(nil), "S[0:2][1:3:]"; got != want {
		t.Errorf("elSameA.SourceString(nil) = %q, want %q", got, want)
	}

	elSameB, err := s.Slice(env, &ir.SliceExpr{Src: &ast.SliceExpr{}, Axes: []ir.SliceAxis{{}, {}}, Typ: typ2D}, []engine.SliceAxis{
		{Low: &stubBound{id: "0"}, High: &stubBound{id: "2"}},
		{Low: &stubBound{id: "1"}, High: &stubBound{id: "3"}},
	}, typ2D)
	if err != nil {
		t.Fatalf("Slice() unexpected error: %v", err)
	}
	if !elSameA.(*slice).path.Same(elSameB.(*slice).path) {
		t.Errorf("elSameA.path.Same(elSameB.path) = false, want true")
	}

	elDiffInner, err := s.Slice(env, omittedStrideAxis1Expr, []engine.SliceAxis{
		{Low: low0Stub, High: high0Stub},
		{Low: low0Stub, High: high0Stub},
	}, typ2D)
	if err != nil {
		t.Fatalf("Slice() unexpected error: %v", err)
	}
	if elSameA.(*slice).path.Same(elDiffInner.(*slice).path) {
		t.Errorf("elSameA.path.Same(elDiffInner.path) = true, want false")
	}
}

func TestSliceMultiAxisFallbackUnique(t *testing.T) {
	s := newTest2DSlice("S")
	env := newTestEnv()
	typ2D := irhelper.SliceType(ir.TypeExpr(nil, ir.IntType()), 2)

	okLow := &stubBound{id: "0", expr: irhelper.IntNumberAs(0, ir.IntType())}
	okHigh := &stubBound{id: "2", expr: irhelper.IntNumberAs(2, ir.IntType())}
	unknownBound := &stubBound{id: "u", typ: ir.UnknownType()}
	nonCanonBound := &nonCanonicalBound{}

	sliceExpr := &ir.SliceExpr{
		Src:  &ast.SliceExpr{},
		Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{}}, {Src: &ast.SliceExpr{}}},
		Typ:  typ2D,
	}
	for _, axes := range [][]engine.SliceAxis{
		{{Low: okLow, High: okHigh}, {Low: unknownBound}},
		{{Low: okLow, High: okHigh}, {High: unknownBound}},
		{{Low: okLow, High: okHigh}, {Stride: unknownBound}},
		{{Low: okLow, High: okHigh}, {Low: nonCanonBound}},
		{{Low: okLow, High: okHigh}, {High: nonCanonBound}},
		{{Low: okLow, High: okHigh}, {Stride: nonCanonBound}},
	} {
		el1, err := s.Slice(env, sliceExpr, axes, typ2D)
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		el2, err := s.Slice(env, sliceExpr, axes, typ2D)
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		if el1.(*slice).path.Same(el2.(*slice).path) {
			t.Errorf("Slice multi-axis fallback paths unexpectedly matched for axes %+v", axes)
		}
	}
}

func TestSliceMultiAxisExprErrors(t *testing.T) {
	s := newTest2DSlice("S")
	env := newTestEnv()
	typ2D := irhelper.SliceType(ir.TypeExpr(nil, ir.IntType()), 2)

	okBound := &stubBound{id: "0"}
	unknownBound := &stubBound{id: "u", typ: ir.UnknownType()}
	badExpr := &stubBound{id: "badExpr", exprErr: errors.New("expr boom")}
	badAlg := &stubBound{id: "badAlg", algErr: errors.New("alg boom")}
	sliceExpr := &ir.SliceExpr{
		Src:  &ast.SliceExpr{},
		Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{}}, {Src: &ast.SliceExpr{}}},
		Typ:  typ2D,
	}

	tests := []struct {
		name    string
		axes    []engine.SliceAxis
		wantErr string
	}{
		{
			name:    "inner low expr error",
			axes:    []engine.SliceAxis{{Low: okBound}, {Low: badExpr}},
			wantErr: "expr boom",
		},
		{
			name:    "inner high expr error",
			axes:    []engine.SliceAxis{{Low: okBound}, {High: badExpr}},
			wantErr: "expr boom",
		},
		{
			name:    "inner stride expr error",
			axes:    []engine.SliceAxis{{Low: okBound}, {Stride: badExpr}},
			wantErr: "expr boom",
		},
		{
			name:    "inner low alg error",
			axes:    []engine.SliceAxis{{Low: okBound}, {Low: badAlg}},
			wantErr: "alg boom",
		},
		{
			name:    "inner high alg error",
			axes:    []engine.SliceAxis{{Low: okBound}, {High: badAlg}},
			wantErr: "alg boom",
		},
		{
			name:    "inner stride alg error",
			axes:    []engine.SliceAxis{{Low: okBound}, {Stride: badAlg}},
			wantErr: "alg boom",
		},
		{
			name:    "inner error after non-canonical axis 0",
			axes:    []engine.SliceAxis{{Low: unknownBound}, {Low: badExpr}},
			wantErr: "expr boom",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.Slice(env, sliceExpr, tc.axes, typ2D); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Slice() error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
