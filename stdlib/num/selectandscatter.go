package num

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapeinference"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

type selectAndScatterParams struct {
	window   []int
	strides  []int
	paddings [][2]int
}

func parseSelectAndScatterParams(els []ir.Element) (selectAndScatterParams, error) {
	var p selectAndScatterParams
	var err error
	if p.window, err = optionalIntSliceFromElement(els[0]); err != nil {
		return p, err
	}
	if p.strides, err = optionalIntSliceFromElement(els[1]); err != nil {
		return p, err
	}
	p.paddings, err = paddingsFromElement(els[2])
	return p, err
}

// makeSelectAndScatterShape builds a placeholder shape from el after rejecting negative dimensions,
// because shapes.Make panics on negative axis lengths.
func makeSelectAndScatterShape(paramName string, el ir.Element) (shapes.Shape, error) {
	dims, err := elements.AxesFromElement(el)
	if err != nil {
		return shapes.Invalid(), err
	}
	for _, dim := range dims {
		if dim < 0 {
			return shapes.Invalid(), ir.CompileErrorF("SelectAndScatter: %s shape %v contains negative dimension %d", paramName, dims, dim)
		}
	}
	return shapes.Make(dtypes.Float32, dims...), nil
}

func evalSelectAndScatterShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	operandShape, err := makeSelectAndScatterShape("operand", args[0])
	if err != nil {
		return nil, err
	}
	sourceShape, err := makeSelectAndScatterShape("source", args[1])
	if err != nil {
		return nil, err
	}
	p, err := parseSelectAndScatterParams(args[2:5])
	if err != nil {
		return nil, err
	}
	if _, err := shapeinference.SelectAndScatter(
		operandShape,
		sourceShape,
		p.window, p.strides, p.paddings,
	); err != nil {
		return nil, ir.CompileErrorF("%v", err)
	}
	return []ir.Element{args[0]}, nil
}

type selectAndScatterFunc = func(operand, source compute.Value, windowDimensions, windowStrides []int, paddings [][2]int) (compute.Value, error)

func buildSelectAndScatter(name string, f func(compute.Function) selectAndScatterFunc) builtin.Builder {
	return builtin.ImplementBuiltin(name, func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		p, err := parseSelectAndScatterParams(genArgs[:3])
		if err != nil {
			return nil, err
		}
		mat := builtin.Materialiser(env)
		operand, err := materialise.Element(mat, args[0])
		if err != nil {
			return nil, err
		}
		source, err := materialise.Element(mat, args[1])
		if err != nil {
			return nil, err
		}
		op, err := f(env.Engine().Graph())(operand, source, p.window, p.strides, p.paddings)
		if err != nil {
			return nil, err
		}
		return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
	})
}
