package num

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func checkReverseAxes(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	axesSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	axes, err := coreiface.MapSlice(elements.IntFromElement, axesSlice.Elements())
	if err != nil {
		return nil, err
	}
	if len(axes) == 0 {
		return []ir.Element{args[0]}, nil
	}
	shapeSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	rank := shapeSlice.Len()
	seen := make([]bool, rank)
	for _, axis := range axes {
		if axis < 0 || axis >= rank {
			shapeS := ir.ExprString(env.ExprEval(), call.Expr(), shapeSlice)
			return nil, ir.CompileErrorF("reverse axis %d out of bound for array with %d axes (with axis lengths: %s)", axis, rank, shapeS)
		}
		if seen[axis] {
			return nil, ir.CompileErrorF("duplicate reverse axis %d", axis)
		}
		seen[axis] = true
	}
	return []ir.Element{args[0]}, nil
}

func evalReverse(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	axes, err := elements.Map(elements.IntFromElement, genArgs[0])
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().Reverse(x, axes...)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
