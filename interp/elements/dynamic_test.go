package elements_test

import (
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/gobackend"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/csteager"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	gxast "github.com/gx-org/gx/src/gx/ast"
)

type testGoNode struct {
	elements.Node
	gr  compute.Function
	val compute.Value
	typ ir.Type
	sh  shapes.Shape
}

func newTestGoNode(gr compute.Function, val compute.Value, typ ir.Type) (*testGoNode, error) {
	sh, err := gr.Builder().OpShape(val)
	if err != nil {
		return nil, err
	}
	return &testGoNode{gr: gr, val: val, typ: typ, sh: sh}, nil
}

func (n *testGoNode) Type() ir.Type                    { return n.typ }
func (n *testGoNode) EvalShape() (shapes.Shape, error) { return n.sh, nil }
func (n *testGoNode) Value() compute.Value             { return n.val }

func (n *testGoNode) BinaryOp(_ *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	out, err := n.gr.Add(n.val, y.(*testGoNode).val)
	if err != nil {
		return nil, err
	}
	return newTestGoNode(n.gr, out, typ)
}

func (n *testGoNode) Cast(_ *engine.Env, _ ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	v, err := n.gr.ConvertDType(n.val, ir.ToArrayType(target).DataType().Kind().DType())
	if err != nil {
		return nil, err
	}
	return newTestGoNode(n.gr, v, target)
}

type goDynamicEngine struct {
	engine.Engine
	fn   compute.Function
	caps compute.Capabilities
}

func (e *goDynamicEngine) Graph() compute.Function            { return e.fn }
func (e *goDynamicEngine) Capabilities() compute.Capabilities { return e.caps }

func (e *goDynamicEngine) ElementsFromNodes(_ ir.Evaluator, nodes []compute.Value, types []ir.Type) ([]ir.Element, error) {
	els := make([]ir.Element, len(nodes))
	for i, node := range nodes {
		var err error
		if els[i], err = newTestGoNode(e.fn, node, types[i]); err != nil {
			return nil, err
		}
	}
	return els, nil
}

func (e *goDynamicEngine) ElementFromHostValue(_ ir.Evaluator, cst engine.Constant) (engine.ConstantElement, error) {
	return elements.NewConstantNode(nil, e, cst, func(val compute.Value, typ ir.Type) (*testGoNode, error) {
		return newTestGoNode(e.fn, val, typ)
	})
}

type goNoNodesEngine struct {
	engine.Engine
	fn   compute.Function
	caps compute.Capabilities
}

func (e *goNoNodesEngine) Graph() compute.Function            { return e.fn }
func (e *goNoNodesEngine) Capabilities() compute.Capabilities { return e.caps }

type goStaticEngine struct {
	engine.Engine
	fn compute.Function
}

func (e *goStaticEngine) Graph() compute.Function { return e.fn }

func setupGoDynamicEnv(t *testing.T, dimDType dtypes.DType) (compute.Backend, compute.Builder, *engine.Env, *elements.DynamicAxis) {
	t.Helper()
	bck, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New() failed: %v", err)
	}
	t.Cleanup(bck.Finalize)
	bld := bck.Builder("test_dynamic_axis")
	fn := bld.Main()
	x, err := fn.Parameter("x", shapes.MakeDynamic(dtypes.Float32, []int{shapes.DynamicDim, 3}, []string{"batch", ""}), nil)
	if err != nil {
		t.Fatalf("Parameter() failed: %v", err)
	}
	caps := bck.Capabilities()
	if dimDType != dtypes.InvalidDType {
		caps.DynamicDimDType = dimDType
	}
	env := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goDynamicEngine{fn: fn, caps: caps})
	batch, err := elements.BindDynamicAxis(env, x, 0, "batch")
	if err != nil {
		t.Fatalf("BindDynamicAxis() failed: %v", err)
	}
	return bck, bld, env, batch
}

func readScalarInt64(t *testing.T, buf compute.Buffer, wantDType dtypes.DType) int64 {
	t.Helper()
	sh, err := buf.Shape()
	if err != nil || sh.DType != wantDType {
		t.Fatalf("out shape = (%v, %v), want dtype %s", sh, err, wantDType)
	}
	if wantDType == dtypes.Int32 {
		v := []int32{0}
		if err := buf.ToFlatData(v); err != nil {
			t.Fatalf("ToFlatData() failed: %v", err)
		}
		return int64(v[0])
	}
	v := []int64{0}
	if err := buf.ToFlatData(v); err != nil {
		t.Fatalf("ToFlatData() failed: %v", err)
	}
	return v[0]
}

func runUnaryNeg(t *testing.T, dimDType, inputDType dtypes.DType, typ ir.Type, wantDType dtypes.DType) {
	t.Helper()
	bck, bld, env, batch := setupGoDynamicEnv(t, dimDType)
	if inputDType != dtypes.InvalidDType {
		val, err := bld.Main().ConvertDType(batch.DynamicDimensionSpec().Value, inputDType)
		if err != nil {
			t.Fatalf("ConvertDType(%s) failed: %v", inputDType, err)
		}
		batch = elements.NewDynamicAxis("batch", val)
	}
	posEl, err := batch.UnaryOp(env, &ir.UnaryExpr{Src: &gxast.UnaryExpr{Op: token.ADD}}, typ)
	if err != nil || posEl != batch {
		t.Fatalf("UnaryOp(+) = (%v, %v), want (%v, nil)", posEl, err, batch)
	}
	negEl, err := batch.UnaryOp(env, &ir.UnaryExpr{Src: &gxast.UnaryExpr{Op: token.SUB}}, typ)
	if err != nil {
		t.Fatalf("UnaryOp(-) failed: %v", err)
	}
	if _, ok := negEl.(engine.ConstantElement); ok {
		t.Fatalf("%T implements ConstantElement, want non-constant runtime scalar", negEl)
	}
	if sh, err := elements.ShapeFromElement(negEl); err != nil || !sh.IsScalar() || sh.DType != wantDType {
		t.Fatalf("EvalShape() = (%s, %v), want scalar %s", sh, err, wantDType)
	}
	outs := []compute.Value{negEl.(*testGoNode).Value()}
	if typ == ir.IntType() {
		one, err := env.Engine().ElementFromHostValue(nil, numbers.NewInt(1))
		if err != nil {
			t.Fatalf("ElementFromHostValue(1) failed: %v", err)
		}
		// ConstantNode.BinaryOp must not fold -B as -1 via csteager.Binary.
		sumEl, err := one.BinaryOp(env, &ir.BinaryExpr{Src: &gxast.BinaryExpr{Op: token.ADD}}, negEl, ir.IntType())
		if err != nil {
			t.Fatalf("1 + (-B) failed: %v", err)
		}
		castEl, err := negEl.Cast(env, nil, ir.Float32Type())
		if err != nil {
			t.Fatalf("float32(-B) failed: %v", err)
		}
		outs = append(outs, sumEl.(*testGoNode).Value(), castEl.(*testGoNode).Value())
	}
	if err := bld.Main().Return(outs, nil); err != nil {
		t.Fatalf("Return() failed: %v", err)
	}
	exec, err := bld.Compile()
	if err != nil {
		t.Fatalf("Compile() failed: %v", err)
	}
	defer exec.Finalize()

	for _, batchSize := range []int{6, 10} {
		buf, err := bck.BufferFromFlatData(0, make([]float32, batchSize*3), shapes.Make(dtypes.Float32, batchSize, 3))
		if err != nil {
			t.Fatalf("BufferFromFlatData(%d) failed: %v", batchSize, err)
		}
		res, err := exec.Execute([]compute.Buffer{buf}, []bool{false}, 0)
		if err != nil {
			t.Fatalf("Execute(%d) failed: %v", batchSize, err)
		}
		if got := readScalarInt64(t, res[0], wantDType); got != -int64(batchSize) {
			t.Errorf("UnaryOp(-%d) = %d, want %d", batchSize, got, -batchSize)
		}
		if typ != ir.IntType() {
			continue
		}
		if got := readScalarInt64(t, res[1], dtypes.Int64); got != int64(1-batchSize) {
			t.Errorf("1 + (-%d) = %d, want %d", batchSize, got, 1-batchSize)
		}
		f32 := []float32{0}
		if err := res[2].ToFlatData(f32); err != nil {
			t.Fatalf("ToFlatData(float32) failed: %v", err)
		}
		if f32[0] != -float32(batchSize) {
			t.Errorf("float32(-%d) = %v, want %v", batchSize, f32[0], -float32(batchSize))
		}
	}
}

func TestDynamicAxisUnaryOp(t *testing.T) {
	t.Run("int64", func(t *testing.T) {
		runUnaryNeg(t, dtypes.InvalidDType, dtypes.InvalidDType, ir.IntType(), dtypes.Int64)
	})
	t.Run("int32_to_int64", func(t *testing.T) { runUnaryNeg(t, dtypes.Int32, dtypes.Int32, ir.IntType(), dtypes.Int64) })
	t.Run("int32", func(t *testing.T) { runUnaryNeg(t, dtypes.Int32, dtypes.Int32, ir.Int32Type(), dtypes.Int32) })
	t.Run("errors", func(t *testing.T) {
		_, bld, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
		caps := env.Engine().(engine.DynamicShapesEngine).Capabilities()
		nilAxis := elements.NewDynamicAxis("unresolved", nil)
		staticEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goNoNodesEngine{fn: bld.Main()})
		noCapsEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goStaticEngine{fn: bld.Main()})
		noNodesEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goNoNodesEngine{fn: bld.Main(), caps: caps})
		for _, tc := range []struct {
			name    string
			env     *engine.Env
			axis    *elements.DynamicAxis
			op      token.Token
			wantErr string
		}{
			{"unsupported_op", env, batch, token.XOR, "not supported"},
			{"nil_value", env, nilAxis, token.SUB, "has no runtime value"},
			{"static_engine", staticEnv, batch, token.SUB, "dynamic shapes are not supported"},
			{"non_dynamic_engine", noCapsEnv, batch, token.SUB, "dynamic shapes are not supported"},
			{"missing_elements_from_nodes", noNodesEnv, batch, token.SUB, "does not support runtime scalar elements"},
		} {
			if _, err := tc.axis.UnaryOp(tc.env, &ir.UnaryExpr{Src: &gxast.UnaryExpr{Op: tc.op}}, ir.IntType()); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: error = %v, want substring %q", tc.name, err, tc.wantErr)
			}
		}
	})
}

type underNumElement struct {
	engine.NumericalElement
	under ir.Element
}

func (w underNumElement) Under() (ir.Element, error) { return w.under, nil }

func binExpr(op token.Token) *ir.BinaryExpr {
	return &ir.BinaryExpr{Src: &gxast.BinaryExpr{Op: op}}
}

func mustConst(t *testing.T, env *engine.Env, v int) engine.ConstantElement {
	t.Helper()
	el, err := env.Engine().ElementFromHostValue(nil, numbers.NewInt(v))
	if err != nil {
		t.Fatal(err)
	}
	return el
}

func runBinaryOps(t *testing.T, dimDType, inputDType dtypes.DType, typ ir.Type, wantDType dtypes.DType) {
	t.Helper()
	bck, bld, env, batch := setupGoDynamicEnv(t, dimDType)
	fn := bld.Main()
	if inputDType != dtypes.InvalidDType {
		val, err := fn.ConvertDType(batch.DynamicDimensionSpec().Value, inputDType)
		if err != nil {
			t.Fatalf("ConvertDType(%s) failed: %v", inputDType, err)
		}
		batch = elements.NewDynamicAxis("batch", val)
	}
	wrapped := underNumElement{NumericalElement: batch, under: batch}
	ten := mustConst(t, env, 10)

	specs := []struct {
		op      token.Token
		lhsDyn  bool
		rhs     engine.NumericalElement
		resType ir.Type
		wantInt func(int64) int64
		wantCmp func(int64) bool
	}{
		{op: token.ADD, lhsDyn: true, rhs: mustConst(t, env, 3), resType: typ, wantInt: func(b int64) int64 { return b + 3 }},
		{op: token.SUB, lhsDyn: false, rhs: batch, resType: typ, wantInt: func(b int64) int64 { return 10 - b }},
		{op: token.ADD, lhsDyn: false, rhs: wrapped, resType: typ, wantInt: func(b int64) int64 { return 10 + b }},
		{op: token.MUL, lhsDyn: true, rhs: batch, resType: typ, wantInt: func(b int64) int64 { return b * b }},
		{op: token.QUO, lhsDyn: true, rhs: mustConst(t, env, 2), resType: typ, wantInt: func(b int64) int64 { return b / 2 }},
		{op: token.REM, lhsDyn: true, rhs: mustConst(t, env, 3), resType: typ, wantInt: func(b int64) int64 { return b % 3 }},
		{op: token.SHL, lhsDyn: true, rhs: mustConst(t, env, 1), resType: typ, wantInt: func(b int64) int64 { return b << 1 }},
		{op: token.SHR, lhsDyn: true, rhs: mustConst(t, env, 1), resType: typ, wantInt: func(b int64) int64 { return b >> 1 }},
		{op: token.AND, lhsDyn: true, rhs: mustConst(t, env, 3), resType: typ, wantInt: func(b int64) int64 { return b & 3 }},
		{op: token.OR, lhsDyn: true, rhs: mustConst(t, env, 1), resType: typ, wantInt: func(b int64) int64 { return b | 1 }},
		{op: token.XOR, lhsDyn: true, rhs: mustConst(t, env, 3), resType: typ, wantInt: func(b int64) int64 { return b ^ 3 }},
		{op: token.EQL, lhsDyn: true, rhs: mustConst(t, env, 6), resType: ir.BoolType(), wantCmp: func(b int64) bool { return b == 6 }},
		{op: token.NEQ, lhsDyn: true, rhs: mustConst(t, env, 6), resType: ir.BoolType(), wantCmp: func(b int64) bool { return b != 6 }},
		{op: token.LSS, lhsDyn: true, rhs: mustConst(t, env, 8), resType: ir.BoolType(), wantCmp: func(b int64) bool { return b < 8 }},
		{op: token.LEQ, lhsDyn: false, rhs: batch, resType: ir.BoolType(), wantCmp: func(b int64) bool { return 10 <= b }},
		{op: token.GTR, lhsDyn: true, rhs: mustConst(t, env, 6), resType: ir.BoolType(), wantCmp: func(b int64) bool { return b > 6 }},
		{op: token.GEQ, lhsDyn: true, rhs: mustConst(t, env, 7), resType: ir.BoolType(), wantCmp: func(b int64) bool { return b >= 7 }},
	}

	outs := make([]compute.Value, len(specs))
	for i, s := range specs {
		var el engine.NumericalElement
		var err error
		if s.lhsDyn {
			el, err = batch.BinaryOp(env, binExpr(s.op), s.rhs, s.resType)
		} else {
			el, err = ten.BinaryOp(env, binExpr(s.op), s.rhs, s.resType)
		}
		if err != nil {
			t.Fatalf("op %s failed: %v", s.op, err)
		}
		if _, isConst := el.(engine.ConstantElement); isConst {
			t.Fatalf("op %s returned ConstantElement %T, want runtime scalar", s.op, el)
		}
		wantOutDType := wantDType
		if s.wantCmp != nil {
			wantOutDType = dtypes.Bool
		}
		if sh, err := elements.ShapeFromElement(el); err != nil || !sh.IsScalar() || sh.DType != wantOutDType {
			t.Fatalf("op %s EvalShape() = (%s, %v), want scalar %s", s.op, sh, err, wantOutDType)
		}
		outs[i] = el.(*testGoNode).Value()
	}
	if err := fn.Return(outs, nil); err != nil {
		t.Fatalf("Return() failed: %v", err)
	}
	exec, err := bld.Compile()
	if err != nil {
		t.Fatalf("Compile() failed: %v", err)
	}
	defer exec.Finalize()

	for _, batchSize := range []int{6, 10} {
		buf, err := bck.BufferFromFlatData(0, make([]float32, batchSize*3), shapes.Make(dtypes.Float32, batchSize, 3))
		if err != nil {
			t.Fatalf("BufferFromFlatData(%d) failed: %v", batchSize, err)
		}
		res, err := exec.Execute([]compute.Buffer{buf}, []bool{false}, 0)
		if err != nil {
			t.Fatalf("Execute(%d) failed: %v", batchSize, err)
		}
		b := int64(batchSize)
		for i, s := range specs {
			if s.wantInt != nil {
				if got := readScalarInt64(t, res[i], wantDType); got != s.wantInt(b) {
					t.Errorf("batch=%d op %s = %d, want %d", batchSize, s.op, got, s.wantInt(b))
				}
				continue
			}
			got := []bool{false}
			if err := res[i].ToFlatData(got); err != nil {
				t.Fatalf("ToFlatData(bool) failed: %v", err)
			}
			if got[0] != s.wantCmp(b) {
				t.Errorf("batch=%d cmp %s = %v, want %v", batchSize, s.op, got[0], s.wantCmp(b))
			}
		}
	}
}

func TestDynamicAxisBinaryOp(t *testing.T) {
	t.Run("int64", func(t *testing.T) {
		runBinaryOps(t, dtypes.InvalidDType, dtypes.InvalidDType, ir.IntType(), dtypes.Int64)
	})
	t.Run("int32_to_int64", func(t *testing.T) {
		runBinaryOps(t, dtypes.Int32, dtypes.Int32, ir.IntType(), dtypes.Int64)
	})
	t.Run("int32", func(t *testing.T) {
		runBinaryOps(t, dtypes.Int32, dtypes.Int32, ir.Int32Type(), dtypes.Int32)
	})
	t.Run("errors", func(t *testing.T) {
		_, bld, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
		caps := env.Engine().(engine.DynamicShapesEngine).Capabilities()
		nilAxis := elements.NewDynamicAxis("unresolved", nil)
		one := mustConst(t, env, 1)
		staticEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goNoNodesEngine{fn: bld.Main()})
		noCapsEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goStaticEngine{fn: bld.Main()})
		noNodesEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goNoNodesEngine{fn: bld.Main(), caps: caps})
		for _, tc := range []struct {
			name    string
			env     *engine.Env
			op      token.Token
			x, y    engine.NumericalElement
			wantErr string
		}{
			{"unsupported_op", env, token.ARROW, batch, one, "not supported"},
			{"nil_lhs_value", env, token.ADD, nilAxis, one, "has no runtime value"},
			{"nil_rhs_value", env, token.ADD, batch, nilAxis, "has no runtime value"},
			{"nil_rhs_element", env, token.ADD, batch, nil, "no backend value"},
			{"static_engine", staticEnv, token.ADD, batch, one, "dynamic shapes are not supported"},
			{"non_dynamic_engine", noCapsEnv, token.ADD, batch, one, "dynamic shapes are not supported"},
			{"missing_elements_from_nodes", noNodesEnv, token.ADD, batch, one, "does not support runtime scalar elements"},
		} {
			if _, err := tc.x.BinaryOp(tc.env, binExpr(tc.op), tc.y, ir.IntType()); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: error = %v, want substring %q", tc.name, err, tc.wantErr)
			}
		}
	})
}

type errUnderNumElement struct {
	engine.NumericalElement
	err error
}

func (w errUnderNumElement) Under() (ir.Element, error) { return nil, w.err }

type fallbackRecorderNode struct {
	*testGoNode
	called bool
}

func (n *fallbackRecorderNode) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	n.called = true
	return n.testGoNode.BinaryOp(env, expr, y, typ)
}

func TestBinaryOpWithDynamicFallback(t *testing.T) {
	t.Run("csteager_skips_dynamic_rhs", func(t *testing.T) {
		_, _, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
		ten := numbers.NewInt(10)
		three := mustConst(t, env, 3)
		wrapped := underNumElement{NumericalElement: batch, under: batch}
		underErr := errors.New("under failure")

		for _, rhs := range []engine.NumericalElement{batch, wrapped, nil} {
			got, err := csteager.Binary(env, binExpr(token.ADD), ir.IntType(), ten, rhs)
			if err != nil || got != nil {
				t.Errorf("csteager.Binary(10 + %T) = (%v, %v), want (nil, nil)", rhs, got, err)
			}
		}
		if _, err := csteager.Binary(env, binExpr(token.ADD), ir.IntType(), ten, errUnderNumElement{err: underErr}); !errors.Is(err, underErr) {
			t.Errorf("csteager.Binary(errUnder) = %v, want %v", err, underErr)
		}
		got, err := csteager.Binary(env, binExpr(token.ADD), ir.IntType(), ten, three)
		if err != nil {
			t.Fatalf("csteager.Binary(10 + 3) failed: %v", err)
		}
		v, ok := constants.ToInt64(got)
		if !ok || v != 13 {
			t.Errorf("csteager.Binary(10 + 3) = (%v, %v), want 13", got, ok)
		}
	})

	t.Run("fallback_and_dynamic_dispatch", func(t *testing.T) {
		bck, bld, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
		fn := bld.Main()
		ten := mustConst(t, env, 10)
		three := mustConst(t, env, 3)
		wrapped := underNumElement{NumericalElement: batch, under: batch}

		folded, err := ten.BinaryOp(env, binExpr(token.ADD), three, ir.IntType())
		if err != nil {
			t.Fatalf("ten.BinaryOp(3) failed: %v", err)
		}
		foldedCst, ok := folded.(engine.ConstantElement)
		if !ok {
			t.Fatalf("ten.BinaryOp(3) returned %T, want ConstantElement", folded)
		}
		if got, err := elements.IntFromElement(foldedCst); err != nil || got != 13 {
			t.Errorf("ten.BinaryOp(3) = (%d, %v), want (13, nil)", got, err)
		}

		tenNode := ten.(*elements.ConstantNode[*testGoNode]).Node()
		threeNode := three.(*elements.ConstantNode[*testGoNode]).Node()
		rec := &fallbackRecorderNode{testGoNode: tenNode}
		fallbackRes, err := elements.BinaryOpWithDynamicFallback(env, binExpr(token.ADD), rec, threeNode, ir.IntType())
		if err != nil {
			t.Fatalf("BinaryOpWithDynamicFallback(static, static) failed: %v", err)
		}
		if !rec.called {
			t.Errorf("expected x.BinaryOp fallback to be called for non-dynamic operands")
		}

		subRes, err := elements.BinaryOpWithDynamicFallback(env, binExpr(token.SUB), tenNode, batch, ir.IntType())
		if err != nil {
			t.Fatalf("BinaryOpWithDynamicFallback(10, batch) failed: %v", err)
		}
		lhsDynRes, err := elements.BinaryOpWithDynamicFallback(env, binExpr(token.MUL), batch, tenNode, ir.IntType())
		if err != nil {
			t.Fatalf("BinaryOpWithDynamicFallback(batch, 10) failed: %v", err)
		}
		wrappedRes, err := ten.BinaryOp(env, binExpr(token.SUB), wrapped, ir.IntType())
		if err != nil {
			t.Fatalf("ten.BinaryOp(wrapped) failed: %v", err)
		}
		directDynRes, err := elements.DynamicBinaryOp(env, binExpr(token.ADD), ten, batch, ir.IntType())
		if err != nil {
			t.Fatalf("DynamicBinaryOp(10, batch) failed: %v", err)
		}

		outs := []compute.Value{
			fallbackRes.(*testGoNode).Value(),
			subRes.(*testGoNode).Value(),
			lhsDynRes.(*testGoNode).Value(),
			wrappedRes.(*testGoNode).Value(),
			directDynRes.(*testGoNode).Value(),
		}
		if err := fn.Return(outs, nil); err != nil {
			t.Fatalf("Return() failed: %v", err)
		}
		exec, err := bld.Compile()
		if err != nil {
			t.Fatalf("Compile() failed: %v", err)
		}
		defer exec.Finalize()

		for _, batchSize := range []int{4, 7} {
			buf, err := bck.BufferFromFlatData(0, make([]float32, batchSize*3), shapes.Make(dtypes.Float32, batchSize, 3))
			if err != nil {
				t.Fatalf("BufferFromFlatData(%d) failed: %v", batchSize, err)
			}
			res, err := exec.Execute([]compute.Buffer{buf}, []bool{false}, 0)
			if err != nil {
				t.Fatalf("Execute(%d) failed: %v", batchSize, err)
			}
			b := int64(batchSize)
			wants := []int64{13, 10 - b, b * 10, 10 - b, 10 + b}
			for i, want := range wants {
				if got := readScalarInt64(t, res[i], dtypes.Int64); got != want {
					t.Errorf("batch=%d out[%d] = %d, want %d", batchSize, i, got, want)
				}
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		_, bld, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
		ten := mustConst(t, env, 10)
		nilAxis := elements.NewDynamicAxis("unresolved", nil)
		staticEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, &goStaticEngine{fn: bld.Main()})
		underErr := errors.New("under failure")
		errEl := errUnderNumElement{err: underErr}

		for _, tc := range []struct {
			name    string
			fn      func() error
			wantErr string
		}{
			{
				name: "constant_rhs_nil_value",
				fn: func() error {
					_, err := ten.BinaryOp(env, binExpr(token.ADD), nilAxis, ir.IntType())
					return err
				},
				wantErr: "has no runtime value",
			},
			{
				name: "constant_rhs_static_engine",
				fn: func() error {
					_, err := ten.BinaryOp(staticEnv, binExpr(token.ADD), batch, ir.IntType())
					return err
				},
				wantErr: "dynamic shapes are not supported",
			},
			{
				name: "fallback_lhs_under_err",
				fn: func() error {
					_, err := elements.BinaryOpWithDynamicFallback(env, binExpr(token.ADD), errEl, batch, ir.IntType())
					return err
				},
				wantErr: underErr.Error(),
			},
			{
				name: "fallback_rhs_under_err",
				fn: func() error {
					_, err := elements.BinaryOpWithDynamicFallback(env, binExpr(token.ADD), ten, errEl, ir.IntType())
					return err
				},
				wantErr: underErr.Error(),
			},
		} {
			if err := tc.fn(); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: error = %v, want substring %q", tc.name, err, tc.wantErr)
			}
		}
	})
}

type nilValueNode struct {
	engine.NumericalElement
}

func (nilValueNode) Value() compute.Value { return nil }

func TestDynamicDimensionSpecs(t *testing.T) {
	_, bld, env, batch := setupGoDynamicEnv(t, dtypes.InvalidDType)
	fn := bld.Main()
	two := mustConst(t, env, 2)
	three := mustConst(t, env, 3)
	negOne := mustConst(t, env, shapes.DynamicDim)
	negTwo := mustConst(t, env, -2)

	specs, dims, hasDyn, err := elements.DynamicDimensionSpecs([]ir.Element{two, three})
	if err != nil {
		t.Fatalf("DynamicDimensionSpecs(static) failed: %v", err)
	}
	wantStatic := []compute.DynamicDimensionSpec{{Static: 2}, {Static: 3}}
	if hasDyn || !slices.Equal(dims, []int{2, 3}) || !slices.Equal(specs, wantStatic) {
		t.Errorf("static = (%v, %v, %v), want (%v, [2 3], false)", specs, dims, hasDyn, wantStatic)
	}

	dynSpecs, dynDims, hasDyn, err := elements.DynamicDimensionSpecs([]*elements.DynamicAxis{batch})
	if err != nil {
		t.Fatalf("DynamicDimensionSpecs([]*DynamicAxis) failed: %v", err)
	}
	if !hasDyn || !slices.Equal(dynDims, []int{shapes.DynamicDim}) || !slices.Equal(dynSpecs, []compute.DynamicDimensionSpec{batch.DynamicDimensionSpec()}) {
		t.Errorf("[]*DynamicAxis = (%v, %v, %v)", dynSpecs, dynDims, hasDyn)
	}

	wrapped := underNumElement{NumericalElement: batch, under: batch}
	plusOne, err := batch.BinaryOp(env, binExpr(token.ADD), mustConst(t, env, 1), ir.IntType())
	if err != nil {
		t.Fatalf("batch + 1 failed: %v", err)
	}
	exprSpecs, exprDims, hasDyn, err := elements.DynamicDimensionSpecs([]engine.NumericalElement{wrapped, plusOne, three})
	if err != nil {
		t.Fatalf("DynamicDimensionSpecs(expr) failed: %v", err)
	}
	if !hasDyn || !slices.Equal(exprDims, []int{shapes.DynamicDim, shapes.DynamicDim, 3}) {
		t.Fatalf("expr dims/hasDyn = (%v, %v), want ([-1 -1 3], true)", exprDims, hasDyn)
	}
	if exprSpecs[0] != batch.DynamicDimensionSpec() {
		t.Errorf("exprSpecs[0] = %+v, want %+v", exprSpecs[0], batch.DynamicDimensionSpec())
	}
	if !shapes.IsGeneratedAxisName(exprSpecs[1].Name) || exprSpecs[1].Value != plusOne.(*testGoNode).Value() {
		t.Errorf("exprSpecs[1] = %+v, want generated name with plusOne value", exprSpecs[1])
	}
	if exprSpecs[2] != (compute.DynamicDimensionSpec{Static: 3}) {
		t.Errorf("exprSpecs[2] = %+v, want Static:3", exprSpecs[2])
	}

	unnamed := elements.NewDynamicAxis("", batch.DynamicDimensionSpec().Value)
	unresolved := elements.NewDynamicAxis("seq", nil)
	specialSpecs, specialDims, hasDyn, err := elements.DynamicDimensionSpecs([]ir.Element{unnamed, unresolved, negOne})
	if err != nil {
		t.Fatalf("DynamicDimensionSpecs(special) failed: %v", err)
	}
	if !hasDyn || !slices.Equal(specialDims, []int{-1, -1, -1}) {
		t.Fatalf("special dims/hasDyn = (%v, %v), want ([-1 -1 -1], true)", specialDims, hasDyn)
	}
	if !shapes.IsGeneratedAxisName(specialSpecs[0].Name) || specialSpecs[0].Value != batch.DynamicDimensionSpec().Value {
		t.Errorf("unnamed spec = %+v", specialSpecs[0])
	}
	if specialSpecs[1] != (compute.DynamicDimensionSpec{Name: "seq"}) {
		t.Errorf("unresolved spec = %+v, want Name:seq", specialSpecs[1])
	}
	if !shapes.IsGeneratedAxisName(specialSpecs[2].Name) || specialSpecs[2].Value != nil {
		t.Errorf("negOne spec = %+v, want generated inferred spec", specialSpecs[2])
	}

	vecVal, err := fn.Constant([]float32{1, 2}, 2)
	if err != nil {
		t.Fatal(err)
	}
	vecNode, err := newTestGoNode(fn, vecVal, ir.UnknownType())
	if err != nil {
		t.Fatal(err)
	}
	f32Cst, err := numbers.NewElement(env, ir.Float32Type(), float32(1.5))
	if err != nil {
		t.Fatal(err)
	}
	underErr := errors.New("under error")

	for _, tc := range []struct {
		name      string
		axes      []ir.Element
		wantErr   string
		wantUndef bool
	}{
		{name: "empty_name_nil_value", axes: []ir.Element{elements.NewDynamicAxis("", nil)}, wantErr: "empty name and nil runtime value"},
		{name: "negative_dim", axes: []ir.Element{negTwo}, wantErr: "negative length -2"},
		{name: "non_int_const", axes: []ir.Element{f32Cst}, wantErr: "cannot convert"},
		{name: "non_scalar_node", axes: []ir.Element{vecNode}, wantErr: "non-scalar-integer shape"},
		{name: "nil_node_value", axes: []ir.Element{nilValueNode{}}, wantErr: "has no runtime value"},
		{name: "under_error", axes: []ir.Element{errUnderNumElement{err: underErr}}, wantErr: underErr.Error()},
		{name: "nil_element", axes: []ir.Element{nil}, wantUndef: true},
	} {
		_, _, _, err := elements.DynamicDimensionSpecs(tc.axes)
		if tc.wantUndef {
			if !undef.Is(err) {
				t.Errorf("%s: error = %v, want undef", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %v, want substring %q", tc.name, err, tc.wantErr)
		}
	}
}
