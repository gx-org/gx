package elements_test

import (
	"go/token"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/gobackend"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/numbers"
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
