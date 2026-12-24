package elements_test

import (
	"go/token"
	"testing"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/gobackend"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	gxast "github.com/gx-org/gx/src/gx/ast"
)

type crossGraphNode struct {
	elements.Node
	gr      compute.Function
	val     compute.Value
	typ     ir.Type
	sh      shapes.Shape
	lastEnv *engine.Env
}

func newCrossGraphNode(gr compute.Function, val compute.Value, typ ir.Type) (*crossGraphNode, error) {
	return newCrossGraphNodeWithEnv(gr, val, typ, nil)
}

func newCrossGraphNodeWithEnv(gr compute.Function, val compute.Value, typ ir.Type, env *engine.Env) (*crossGraphNode, error) {
	sh, err := gr.Builder().OpShape(val)
	return &crossGraphNode{gr: gr, val: val, typ: typ, sh: sh, lastEnv: env}, err
}

func (n *crossGraphNode) Type() ir.Type                    { return n.typ }
func (n *crossGraphNode) EvalShape() (shapes.Shape, error) { return n.sh, nil }
func (n *crossGraphNode) Value() compute.Value             { return n.val }
func (n *crossGraphNode) UnaryOp(env *engine.Env, _ *ir.UnaryExpr, _ ir.Type) (engine.NumericalElement, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, n.typ, env)
}
func (n *crossGraphNode) BinaryOp(env *engine.Env, _ *ir.BinaryExpr, _ engine.NumericalElement, _ ir.Type) (engine.NumericalElement, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, n.typ, env)
}
func (n *crossGraphNode) Cast(env *engine.Env, _ ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, target, env)
}
func (n *crossGraphNode) Reshape(env *engine.Env, _ ir.Expr, _ []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, typ, env)
}
func (n *crossGraphNode) SliceAt(env *engine.Env, _ *ir.IndexExpr, _ engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, typ, env)
}
func (n *crossGraphNode) Slice(env *engine.Env, _ *ir.SliceExpr, _ []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, typ, env)
}
func (n *crossGraphNode) SliceArray(env *engine.Env, _ ir.Expr, _ engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return newCrossGraphNodeWithEnv(n.gr, n.val, typ, env)
}

type crossGraphEngine struct {
	engine.Engine
	fn   compute.Function
	caps compute.Capabilities
}

func (e *crossGraphEngine) Graph() compute.Function            { return e.fn }
func (e *crossGraphEngine) Capabilities() compute.Capabilities { return e.caps }

func (e *crossGraphEngine) ElementFromHostValue(_ ir.Evaluator, cst engine.Constant) (engine.ConstantElement, error) {
	return elements.NewConstantNode(nil, e, cst, func(val compute.Value, typ ir.Type) (*crossGraphNode, error) {
		return newCrossGraphNode(e.fn, val, typ)
	})
}

func (e *crossGraphEngine) ElementsFromNodes(_ ir.Evaluator, nodes []compute.Value, types []ir.Type) ([]ir.Element, error) {
	els := make([]ir.Element, len(nodes))
	for i, node := range nodes {
		var err error
		if els[i], err = newCrossGraphNode(e.fn, node, types[i]); err != nil {
			return nil, err
		}
	}
	return els, nil
}

type (
	typeEvalStub    struct{ ir.TypeEval }
	nonEagerConst   struct{ engine.Constant }
	graphlessEngine struct{ engine.Engine }
	trackingFn      struct {
		compute.Function
		parentVal compute.Value
	}
)

func (graphlessEngine) Graph() compute.Function { return nil }

func (f *trackingFn) Add(lhs, rhs compute.Value) (compute.Value, error) {
	if lhs == f.parentVal || rhs == f.parentVal {
		return nil, errors.Errorf("Add received parent-graph operand (%v, %v)", lhs, rhs)
	}
	return f.Function.Add(lhs, rhs)
}

func TestConstantNodeCrossGraph(t *testing.T) {
	bck, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New() failed: %v", err)
	}
	t.Cleanup(bck.Finalize)

	bld := bck.Builder("test_constant_cross_graph")
	mainFn := bld.Main()
	rawSubFn, err := mainFn.Closure()
	if err != nil {
		t.Fatalf("Closure() failed: %v", err)
	}

	mainEng := &crossGraphEngine{fn: mainFn, caps: bck.Capabilities()}
	mainEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return nil }, mainEng)

	cstVal, err := numbers.NewConstant(ir.Int32Type(), int32(4))
	if err != nil {
		t.Fatalf("numbers.NewConstant() failed: %v", err)
	}
	cstEl, err := mainEng.ElementFromHostValue(nil, cstVal)
	if err != nil {
		t.Fatalf("ElementFromHostValue() failed: %v", err)
	}
	cst := cstEl.(*elements.ConstantNode[*crossGraphNode])

	subFn := &trackingFn{Function: rawSubFn, parentVal: cst.Value()}
	subEng := &crossGraphEngine{fn: subFn, caps: bck.Capabilities()}
	subEnv := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator { return typeEvalStub{} }, subEng)

	nonEagerEl, err := mainEng.ElementFromHostValue(nil, nonEagerConst{cstVal})
	if err != nil {
		t.Fatalf("ElementFromHostValue(nonEager) failed: %v", err)
	}
	nonEagerCst := nonEagerEl.(*elements.ConstantNode[*crossGraphNode])

	subParamVal, err := subFn.Parameter("p", shapes.Make(dtypes.Int32), nil)
	if err != nil {
		t.Fatalf("Parameter(p) failed: %v", err)
	}
	subParam, err := newCrossGraphNode(subFn, subParamVal, ir.Int32Type())
	if err != nil {
		t.Fatalf("newCrossGraphNode(p) failed: %v", err)
	}
	subDynArr, err := subFn.Parameter("x", shapes.MakeDynamic(dtypes.Float32, []int{shapes.DynamicDim}, []string{"batch"}), nil)
	if err != nil {
		t.Fatalf("Parameter(x) failed: %v", err)
	}
	batch, err := elements.BindDynamicAxis(subEnv, subDynArr, 0, "batch")
	if err != nil {
		t.Fatalf("BindDynamicAxis() failed: %v", err)
	}

	unarySub := &ir.UnaryExpr{Src: &gxast.UnaryExpr{Op: token.SUB}, X: &ir.NumberInt{}}
	binAdd := &ir.BinaryExpr{Src: &gxast.BinaryExpr{Op: token.ADD}}
	arrInt32 := irhelper.ArrayType(ir.Int32Type(), 1)
	compSubEnv := engine.NewEnv(&engine.Registry{CompEvalEngine: graphlessEngine{}, HostEngine: subEng}, nil, func(*engine.Env) ir.Evaluator { return typeEvalStub{} }, graphlessEngine{})
	compMainEnv := engine.NewEnv(&engine.Registry{CompEvalEngine: graphlessEngine{}, HostEngine: mainEng}, nil, func(*engine.Env) ir.Evaluator { return typeEvalStub{} }, graphlessEngine{})

	assertOnFn := func(name string, got ir.Element, wantFn compute.Function, wantEng engine.Engine, checkEnv bool) {
		t.Helper()
		switch g := got.(type) {
		case *elements.ConstantNode[*crossGraphNode]:
			if g.Engine() != wantEng || g.Node().gr != wantFn {
				t.Errorf("%s got (eng=%v, fn=%v), want (%v, %v)", name, g.Engine(), g.Node().gr, wantEng, wantFn)
			}
		case *crossGraphNode:
			if g.gr != wantFn {
				t.Errorf("%s fn = %v, want %v", name, g.gr, wantFn)
			}
			var gotEng engine.Engine
			if g.lastEnv != nil {
				gotEng = g.lastEnv.Engine()
			}
			if checkEnv && gotEng != wantEng {
				t.Errorf("%s delegated env engine = %v, want %v", name, gotEng, wantEng)
			}
		default:
			t.Fatalf("%s unexpected result type %T", name, got)
		}
	}

	for _, tc := range []struct {
		name     string
		wantFn   compute.Function
		wantEng  engine.Engine
		checkEnv bool
		fn       func() (ir.Element, error)
	}{
		{"UnaryOpFolded", subFn, subEng, false, func() (ir.Element, error) { return cst.UnaryOp(subEnv, unarySub, ir.Int32Type()) }},
		{"UnaryOpFallback", subFn, subEng, true, func() (ir.Element, error) { return nonEagerCst.UnaryOp(subEnv, unarySub, ir.Int32Type()) }},
		{"BinaryOpFolded", subFn, subEng, false, func() (ir.Element, error) { return cst.BinaryOp(subEnv, binAdd, cst, ir.Int32Type()) }},
		{"BinaryOpRuntime", subFn, subEng, true, func() (ir.Element, error) { return cst.BinaryOp(subEnv, binAdd, subParam, ir.Int32Type()) }},
		{"BinaryOpDynamicRHS", subFn, subEng, false, func() (ir.Element, error) { return cst.BinaryOp(subEnv, binAdd, batch, ir.Int32Type()) }},
		{"DynamicBinaryOpConstantRHS", subFn, subEng, false, func() (ir.Element, error) { return elements.DynamicBinaryOp(subEnv, binAdd, batch, cst, ir.Int32Type()) }},
		{"CastFolded", subFn, subEng, false, func() (ir.Element, error) { return cst.Cast(subEnv, nil, ir.Float32Type()) }},
		{"CastFallback", subFn, subEng, true, func() (ir.Element, error) { return nonEagerCst.Cast(subEnv, nil, ir.Float32Type()) }},
		{"Slice", subFn, subEng, true, func() (ir.Element, error) { return cst.Slice(subEnv, &ir.SliceExpr{}, nil, arrInt32) }},
		{"SliceAt", subFn, subEng, true, func() (ir.Element, error) { return cst.SliceAt(subEnv, &ir.IndexExpr{}, subParam, ir.Int32Type()) }},
		{"SliceArray", subFn, subEng, true, func() (ir.Element, error) { return cst.SliceArray(subEnv, nil, subParam, ir.Int32Type()) }},
		{"ReshapeIdentity", subFn, subEng, false, func() (ir.Element, error) { return cst.Reshape(subEnv, nil, nil, ir.Int32Type()) }},
		{"ReshapeFallback", subFn, subEng, true, func() (ir.Element, error) { return cst.Reshape(subEnv, nil, []engine.NumericalElement{subParam}, arrInt32) }},
		{"UnaryOpMainEnv", mainFn, mainEng, false, func() (ir.Element, error) { return cst.UnaryOp(mainEnv, unarySub, ir.Int32Type()) }},
		{"SliceAtNilEnv", mainFn, mainEng, false, func() (ir.Element, error) { return cst.SliceAt(nil, &ir.IndexExpr{}, subParam, ir.Int32Type()) }},
		{"SliceArrayEmptyEnv", mainFn, mainEng, false, func() (ir.Element, error) { return cst.SliceArray(&engine.Env{}, nil, subParam, ir.Int32Type()) }},
		{"UnaryOpCompSubEnv", subFn, subEng, false, func() (ir.Element, error) { return cst.UnaryOp(compSubEnv, unarySub, ir.Int32Type()) }},
		{"UnaryOpFallbackCompSubEnv", subFn, subEng, true, func() (ir.Element, error) { return nonEagerCst.UnaryOp(compSubEnv, unarySub, ir.Int32Type()) }},
		{"UnaryOpCompMainEnv", mainFn, mainEng, false, func() (ir.Element, error) { return cst.UnaryOp(compMainEnv, unarySub, ir.Int32Type()) }},
		{"DynamicBinaryOpCompSubEnv", subFn, subEng, false, func() (ir.Element, error) { return cst.BinaryOp(compSubEnv, binAdd, batch, ir.Int32Type()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn()
			if err != nil {
				t.Fatalf("%s failed: %v", tc.name, err)
			}
			assertOnFn(tc.name, got, tc.wantFn, tc.wantEng, tc.checkEnv)
		})
	}
}
