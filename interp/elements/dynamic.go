package elements

import (
	"go/token"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

// DynamicAxis is an int axis length only known at runtime.
//
// Statically, a DynamicAxis is the constant shapes.DynamicDim (-1), so that
// type and shape inference see an unknown axis length. At runtime, its value
// is a backend scalar compute.Value: this is what the element materialises to
// and what is passed to compute.DynamicOps.
type DynamicAxis struct {
	spec compute.DynamicDimensionSpec
}

var (
	_ engine.ConstantElement    = (*DynamicAxis)(nil)
	_ engine.EvalShaper         = (*DynamicAxis)(nil)
	_ engine.DynamicDimensioner = (*DynamicAxis)(nil)
	_ cmp.Canonical             = (*DynamicAxis)(nil)
	_ togo.CompileValue         = (*DynamicAxis)(nil)
	_ ir.WithExpr               = (*DynamicAxis)(nil)
	_ ir.StringSourcer          = (*DynamicAxis)(nil)
)

// dynamicDim is the static value of all dynamic axis lengths.
var dynamicDim = numbers.NewInt(shapes.DynamicDim)

// NewDynamicAxis returns a dynamic axis length named name with runtime value val.
func NewDynamicAxis(name string, val compute.Value) *DynamicAxis {
	return &DynamicAxis{spec: compute.DynamicDimensionSpec{Name: name, Value: val}}
}

// BindDynamicAxis returns a dynamic axis length for the given axis of node.
func BindDynamicAxis(env *engine.Env, node compute.Value, axis int, axisName string) (*DynamicAxis, error) {
	val, err := env.Engine().Graph().DynamicDimensionSize(node, axis)
	if err != nil {
		return nil, err
	}
	return NewDynamicAxis(shapes.UniqueAxisName(axisName), val), nil
}

// DynamicDimensionSpec returns the specification of the dynamic dimension.
func (d *DynamicAxis) DynamicDimensionSpec() compute.DynamicDimensionSpec {
	return d.spec
}

// Constant returns shapes.DynamicDim (-1), the static value of the axis length.
func (d *DynamicAxis) Constant() engine.Constant {
	return dynamicDim
}

// Type of the element.
func (d *DynamicAxis) Type() ir.Type {
	return dynamicDim.Type()
}

// UnaryOp evaluates unary arithmetic on the runtime dimension value when supported.
func (d *DynamicAxis) UnaryOp(env *engine.Env, expr *ir.UnaryExpr, typ ir.Type) (engine.NumericalElement, error) {
	if expr.Src.Op == token.ADD {
		return d, nil
	}
	if expr.Src.Op != token.SUB {
		return nil, errors.Errorf("unary operator %s on dynamic axis length %s not supported", expr.Src.Op, d.spec.Name)
	}
	dynEng, ok := env.Engine().(engine.DynamicShapesEngine)
	if !ok || !dynEng.Capabilities().HasDynamicShapes() {
		return nil, errors.Errorf("dynamic shapes are not supported by engine %T", env.Engine())
	}
	creator, ok := env.Engine().(nodeElementsEngine)
	if !ok {
		return nil, errors.Errorf("engine %T does not support runtime scalar elements", env.Engine())
	}
	if d.spec.Value == nil {
		return nil, errors.Errorf("dynamic axis length %s has no runtime value", d.spec.Name)
	}
	gr := env.Engine().Graph()
	negVal, err := gr.Neg(d.spec.Value)
	if err != nil {
		return nil, err
	}
	if arr := ir.ToArrayType(typ); arr != nil {
		if targetDType := arr.DataType().Kind().DType(); targetDType != dtypes.InvalidDType {
			sh, err := gr.Builder().OpShape(negVal)
			if err != nil {
				return nil, err
			}
			if sh.DType != targetDType {
				if negVal, err = gr.ConvertDType(negVal, targetDType); err != nil {
					return nil, err
				}
			}
		}
	}
	els, err := creator.ElementsFromNodes(env.ExprEval(), []compute.Value{negVal}, []ir.Type{typ})
	if err != nil {
		return nil, err
	}
	return ToNumericalElement(els[0])
}

type nodeElementsEngine interface {
	ElementsFromNodes(ev ir.Evaluator, nodes []compute.Value, types []ir.Type) ([]ir.Element, error)
}

// BinaryOp is not supported yet.
func (d *DynamicAxis) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	// TODO(b/594726324): compute binary operations on the runtime value.
	return nil, errors.Errorf("binary operator %s on dynamic axis length %s not supported", expr.Src.Op, d.spec.Name)
}

// Cast the static value of the axis length.
func (d *DynamicAxis) Cast(env *engine.Env, expr ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	static, err := d.static(env)
	if err != nil {
		return nil, err
	}
	return static.Cast(env, expr, target)
}

// Reshape the static value of the axis length.
func (d *DynamicAxis) Reshape(env *engine.Env, expr ir.Expr, axisLengths []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	static, err := d.static(env)
	if err != nil {
		return nil, err
	}
	return static.Reshape(env, expr, axisLengths, typ)
}

// static returns the engine element of the static value of the axis length.
func (d *DynamicAxis) static(env *engine.Env) (engine.ConstantElement, error) {
	return env.Engine().ElementFromHostValue(env.ExprEval(), dynamicDim)
}

// EvalShape returns the scalar shape of the axis length.
func (d *DynamicAxis) EvalShape() (shapes.Shape, error) {
	return shapes.Make(dynamicDim.Type().Kind().DType()), nil
}

// GoValue returns the static value of the axis length.
func (d *DynamicAxis) GoValue() (any, error) {
	return togo.CpValue(dynamicDim)
}

// AlgExpr returns the algebraic expression of the static value of the axis length.
func (d *DynamicAxis) AlgExpr(ev ir.Evaluator) (cmp.Expr, error) {
	return cmp.ToAlgExpr(ev, dynamicDim)
}

// Expr returns the IR expression of the static value of the axis length.
func (d *DynamicAxis) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	return dynamicDim.Expr(ev, src)
}

// SourceString returns the GX source of the static value of the axis length.
func (d *DynamicAxis) SourceString(from *ir.File) string {
	return dynamicDim.SourceString(from)
}

func (d *DynamicAxis) String() string {
	return d.SourceString(nil)
}
