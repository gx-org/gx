package math

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func evalClamp(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	mat := builtin.Materialiser(env)
	minV, minShape, err := materialise.ElementWithShape(mat, args[0])
	if err != nil {
		return nil, err
	}
	xV, xShape, err := materialise.ElementWithShape(mat, args[1])
	if err != nil {
		return nil, err
	}
	maxV, maxShape, err := materialise.ElementWithShape(mat, args[2])
	if err != nil {
		return nil, err
	}
	// StableHLO Clamp rejects array bounds on a scalar x, so broadcast x when a bound is an array.
	if xShape.IsScalar() {
		outShape := minShape
		if outShape.IsScalar() {
			outShape = maxShape
		}
		if !outShape.IsScalar() {
			xV, err = env.Engine().Graph().BroadcastInDim(xV, outShape, []int{})
			if err != nil {
				return nil, err
			}
		}
	}
	node, err := env.Engine().Graph().Clamp(minV, xV, maxV)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, node, fType.Results.Type())
}
