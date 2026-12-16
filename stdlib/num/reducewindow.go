package num

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapeinference"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

type reduceWindowParams struct {
	window          []int
	strides         []int
	baseDilations   []int
	windowDilations []int
	paddings        [][2]int
}

func parseReduceWindowParams(els []ir.Element) (reduceWindowParams, error) {
	var p reduceWindowParams
	targets := [4]*[]int{&p.window, &p.strides, &p.baseDilations, &p.windowDilations}
	for i, dst := range targets {
		vals, err := optionalIntSliceFromElement(els[i])
		if err != nil {
			return p, err
		}
		*dst = vals
	}
	var err error
	p.paddings, err = paddingsFromElement(els[4])
	return p, err
}

func evalReduceWindowShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	dims, err := elements.AxesFromElement(args[0])
	if err != nil {
		return nil, err
	}
	p, err := parseReduceWindowParams(args[1:6])
	if err != nil {
		return nil, err
	}
	outShape, err := shapeinference.ReduceWindow(
		shapes.Make(dtypes.Float32, dims...),
		p.window, p.strides, p.baseDilations, p.windowDilations, p.paddings,
	)
	if err != nil {
		return nil, ir.CompileErrorF("%v", err)
	}
	outDims := make([]ir.Element, len(outShape.Dimensions))
	for i, dim := range outShape.Dimensions {
		el, err := numbers.NewElement(env, ir.IntType(), dim)
		if err != nil {
			return nil, err
		}
		outDims[i] = el
	}
	return builtin.ToShapeResult(outDims...)
}

func evalReduceWindow(reductionType compute.ReduceOpType) elements.FuncBuiltin {
	return func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		p, err := parseReduceWindowParams(genArgs[:5])
		if err != nil {
			return nil, err
		}
		mat := builtin.Materialiser(env)
		x, err := materialise.Element(mat, args[0])
		if err != nil {
			return nil, err
		}
		op, err := env.Engine().Graph().ReduceWindow(x, reductionType, p.window, p.strides, p.baseDilations, p.windowDilations, p.paddings)
		if err != nil {
			return nil, err
		}
		return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
	}
}
