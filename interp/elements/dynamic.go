package elements

import (
	"go/token"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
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

func convertOperandDType(gr compute.Function, val compute.Value, have, want dtypes.DType) (compute.Value, error) {
	if want == dtypes.InvalidDType || have == want {
		return val, nil
	}
	return gr.ConvertDType(val, want)
}

type binaryGraphOp struct {
	fn    func(compute.Function, compute.Value, compute.Value) (compute.Value, error)
	isCmp bool
}

var binaryGraphOps = map[token.Token]binaryGraphOp{
	token.ADD: {fn: compute.Function.Add},
	token.SUB: {fn: compute.Function.Sub},
	token.MUL: {fn: compute.Function.Mul},
	token.QUO: {fn: compute.Function.Div},
	token.REM: {fn: compute.Function.Rem},
	token.EQL: {fn: compute.Function.Equal, isCmp: true},
	token.NEQ: {fn: compute.Function.NotEqual, isCmp: true},
	token.LSS: {fn: compute.Function.LessThan, isCmp: true},
	token.LEQ: {fn: compute.Function.LessOrEqual, isCmp: true},
	token.GTR: {fn: compute.Function.GreaterThan, isCmp: true},
	token.GEQ: {fn: compute.Function.GreaterOrEqual, isCmp: true},
	token.SHL: {fn: compute.Function.ShiftLeft},
	token.SHR: {fn: compute.Function.ShiftRightArithmetic},
	token.AND: {fn: compute.Function.BitwiseAnd},
	token.OR:  {fn: compute.Function.BitwiseOr},
	token.XOR: {fn: compute.Function.BitwiseXor},
}

func dynamicOperandValue(env *engine.Env, el engine.NumericalElement) (compute.Value, error) {
	core, err := coreiface.ToCore(el)
	if err != nil {
		return nil, err
	}
	if dyn, ok := core.(engine.DynamicDimensioner); ok {
		spec := dyn.DynamicDimensionSpec()
		if spec.Value == nil {
			return nil, errors.Errorf("dynamic axis length %s has no runtime value", spec.Name)
		}
		return spec.Value, nil
	}
	if envNode, ok := core.(interface {
		valueForEnv(*engine.Env) (compute.Value, error)
	}); ok {
		return envNode.valueForEnv(env)
	}
	if node, ok := core.(interface{ Value() compute.Value }); ok {
		if val := node.Value(); val != nil {
			return val, nil
		}
	}
	return nil, errors.Errorf("cannot use %T in dynamic binary operation: no backend value", el)
}

func resolveBinaryDType(xDType, yDType dtypes.DType, typ ir.Type, isCmp bool) dtypes.DType {
	if !isCmp {
		if arr := ir.ToArrayType(typ); arr != nil {
			if target := arr.DataType().Kind().DType(); target != dtypes.InvalidDType {
				return target
			}
		}
	}
	if xDType == yDType {
		return xDType
	}
	if xDType == dtypes.Int64 || yDType == dtypes.Int64 {
		return dtypes.Int64
	}
	return xDType
}

// DynamicBinaryOp evaluates a binary expression involving a dynamic axis length
// on the runtime backend values and wraps the result as a runtime element.
func DynamicBinaryOp(env *engine.Env, expr *ir.BinaryExpr, x, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	spec, ok := binaryGraphOps[expr.Src.Op]
	if !ok {
		return nil, errors.Errorf("binary operator %s on dynamic axis length not supported", expr.Src.Op)
	}
	dynEng, ok := env.Engine().(engine.DynamicShapesEngine)
	if !ok || !dynEng.Capabilities().HasDynamicShapes() {
		return nil, errors.Errorf("dynamic shapes are not supported by engine %T", env.Engine())
	}
	creator, ok := env.Engine().(nodeElementsEngine)
	if !ok {
		return nil, errors.Errorf("engine %T does not support runtime scalar elements", env.Engine())
	}
	gr := env.Engine().Graph()
	xVal, err := dynamicOperandValue(env, x)
	if err != nil {
		return nil, err
	}
	yVal, err := dynamicOperandValue(env, y)
	if err != nil {
		return nil, err
	}
	xSh, err := gr.Builder().OpShape(xVal)
	if err != nil {
		return nil, err
	}
	ySh, err := gr.Builder().OpShape(yVal)
	if err != nil {
		return nil, err
	}
	opDType := resolveBinaryDType(xSh.DType, ySh.DType, typ, spec.isCmp)
	if xVal, err = convertOperandDType(gr, xVal, xSh.DType, opDType); err != nil {
		return nil, err
	}
	if yVal, err = convertOperandDType(gr, yVal, ySh.DType, opDType); err != nil {
		return nil, err
	}
	resVal, err := spec.fn(gr, xVal, yVal)
	if err != nil {
		return nil, err
	}
	els, err := creator.ElementsFromNodes(env.ExprEval(), []compute.Value{resVal}, []ir.Type{typ})
	if err != nil {
		return nil, err
	}
	return ToNumericalElement(els[0])
}

func isDynamicDimensioner(el ir.Element) (bool, error) {
	_, ok, err := coreiface.CastOk[engine.DynamicDimensioner](el)
	return ok, err
}

// BinaryOpWithDynamicFallback evaluates a binary expression via DynamicBinaryOp
// when either operand implements engine.DynamicDimensioner, falling back to
// x.BinaryOp otherwise.
func BinaryOpWithDynamicFallback(env *engine.Env, expr *ir.BinaryExpr, x, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	if xIsDyn, err := isDynamicDimensioner(x); err != nil {
		return nil, err
	} else if xIsDyn {
		return DynamicBinaryOp(env, expr, x, y, typ)
	}
	if yIsDyn, err := isDynamicDimensioner(y); err != nil {
		return nil, err
	} else if yIsDyn {
		return DynamicBinaryOp(env, expr, x, y, typ)
	}
	return x.BinaryOp(env, expr, y, typ)
}

// BinaryOp evaluates binary arithmetic on the runtime dimension value when supported.
func (d *DynamicAxis) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return DynamicBinaryOp(env, expr, d, y, typ)
}

func dynamicDimensionSpecFromElement(axis int, ax ir.Element) (compute.DynamicDimensionSpec, int, bool, error) {
	core, err := coreiface.ToCore(ax)
	if err != nil {
		return compute.DynamicDimensionSpec{}, 0, false, err
	}
	if dyn, ok := core.(engine.DynamicDimensioner); ok {
		spec := dyn.DynamicDimensionSpec()
		if spec.Name == "" {
			if spec.Value == nil {
				return compute.DynamicDimensionSpec{}, 0, false, errors.Errorf("dynamic axis at index %d has empty name and nil runtime value", axis)
			}
			spec.Name = shapes.UniqueAxisName("dim")
		}
		return spec, shapes.DynamicDim, true, nil
	}
	if _, isConst := core.(engine.ConstantElement); !isConst {
		if node, ok := core.(interface{ Value() compute.Value }); ok {
			if shaper, ok := core.(engine.EvalShaper); ok {
				sh, err := shaper.EvalShape()
				if err != nil {
					return compute.DynamicDimensionSpec{}, 0, false, err
				}
				if sh.Ok() && (!sh.IsScalar() || !sh.DType.IsInt()) {
					return compute.DynamicDimensionSpec{}, 0, false, errors.Errorf("dynamic axis at index %d has non-scalar-integer shape %s", axis, sh)
				}
			}
			val := node.Value()
			if val == nil {
				return compute.DynamicDimensionSpec{}, 0, false, errors.Errorf("dynamic axis at index %d (%T) has no runtime value", axis, ax)
			}
			return compute.DynamicDimensionSpec{
				Name:  shapes.UniqueAxisName("dim"),
				Value: val,
			}, shapes.DynamicDim, true, nil
		}
	}
	dim, err := IntFromElement(ax)
	if err != nil {
		return compute.DynamicDimensionSpec{}, 0, false, err
	}
	if dim == shapes.DynamicDim {
		return compute.DynamicDimensionSpec{Name: shapes.UniqueAxisName("inferred")}, shapes.DynamicDim, true, nil
	}
	if dim < 0 {
		return compute.DynamicDimensionSpec{}, 0, false, errors.Errorf("axis at index %d has negative length %d", axis, dim)
	}
	return compute.DynamicDimensionSpec{Static: dim}, dim, false, nil
}

// DynamicDimensionSpecs converts axis-length elements into compute.DynamicDimensionSpec
// entries alongside their static integer dimensions (using shapes.DynamicDim for dynamic
// entries) and reports whether any dimension is dynamic.
func DynamicDimensionSpecs[E ir.Element](axes []E) ([]compute.DynamicDimensionSpec, []int, bool, error) {
	specs := make([]compute.DynamicDimensionSpec, len(axes))
	dims := make([]int, len(axes))
	hasDynamic := false
	for i, ax := range axes {
		spec, dim, isDyn, err := dynamicDimensionSpecFromElement(i, ax)
		if err != nil {
			return nil, nil, false, err
		}
		specs[i] = spec
		dims[i] = dim
		if isDyn {
			hasDynamic = true
		}
	}
	return specs, dims, hasDynamic, nil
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
