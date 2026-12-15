package shape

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

type scatterFunc func(
	operand, scatterIndices, updates compute.Value,
	indexVectorAxis int,
	updateWindowAxes, insertedWindowAxes, scatterAxesToOperandAxes []int,
	indicesAreSorted, uniqueIndices bool,
) (compute.Value, error)

type scatterConfig struct {
	indexVectorAxis          int
	updateWindowAxes         []int
	insertedWindowAxes       []int
	scatterAxesToOperandAxes []int
}

func parseScatterConfig(indexVectorAxisEl, updateWindowAxesEl, insertedWindowAxesEl, scatterAxesToOperandAxesEl ir.Element) (scatterConfig, error) {
	indexVectorAxis, err := elements.IntFromElement(indexVectorAxisEl)
	if err != nil {
		return scatterConfig{}, err
	}
	updateWindowAxes, err := elements.AxesFromElement(updateWindowAxesEl)
	if err != nil {
		return scatterConfig{}, err
	}
	insertedWindowAxes, err := elements.AxesFromElement(insertedWindowAxesEl)
	if err != nil {
		return scatterConfig{}, err
	}
	scatterAxesToOperandAxes, err := elements.AxesFromElement(scatterAxesToOperandAxesEl)
	if err != nil {
		return scatterConfig{}, err
	}
	return scatterConfig{
		indexVectorAxis:          indexVectorAxis,
		updateWindowAxes:         updateWindowAxes,
		insertedWindowAxes:       insertedWindowAxes,
		scatterAxesToOperandAxes: scatterAxesToOperandAxes,
	}, nil
}

// makeScatterShape builds a placeholder shape from el after rejecting negative dimensions,
// because shapes.Make panics on negative axis lengths.
func makeScatterShape(el ir.Element, dtype dtypes.DType, name string) (shapes.Shape, error) {
	dims, err := elements.AxesFromElement(el)
	if err != nil {
		return shapes.Invalid(), err
	}
	for i, dim := range dims {
		if dim < 0 {
			return shapes.Invalid(), ir.CompileErrorF("Scatter %s axis %d has invalid size %d", name, i, dim)
		}
	}
	return shapes.Make(dtype, dims...), nil
}

func validateScatter(operandShape, indicesShape, updatesShape shapes.Shape, cfg scatterConfig) error {
	if _, err := validateSortedUniqueAxes(cfg.updateWindowAxes, updatesShape.Rank(), "updateWindowAxes", "updates"); err != nil {
		return err
	}
	if _, err := validateSortedUniqueAxes(cfg.insertedWindowAxes, operandShape.Rank(), "insertedWindowAxes", "operand"); err != nil {
		return err
	}
	seen := make(map[int]bool, len(cfg.scatterAxesToOperandAxes))
	for i, axis := range cfg.scatterAxesToOperandAxes {
		if axis < 0 || axis >= operandShape.Rank() {
			return ir.CompileErrorF("scatterAxesToOperandAxes[%d] = %d out of range [0, %d) for operand of rank %d", i, axis, operandShape.Rank(), operandShape.Rank())
		}
		if seen[axis] {
			return ir.CompileErrorF("scatterAxesToOperandAxes axis %d specified more than once", axis)
		}
		seen[axis] = true
	}
	if _, err := shapeinference.Scatter(
		operandShape,
		indicesShape,
		updatesShape,
		cfg.indexVectorAxis,
		cfg.updateWindowAxes,
		cfg.insertedWindowAxes,
		cfg.scatterAxesToOperandAxes,
	); err != nil {
		return ir.CompileErrorF("%v", err)
	}
	return nil
}

func checkScatterShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	cfg, err := parseScatterConfig(args[3], args[4], args[5], args[6])
	if err != nil {
		return nil, err
	}
	operandShape, err := makeScatterShape(args[0], dtypes.Float32, "operand")
	if err != nil {
		return nil, err
	}
	indicesShape, err := makeScatterShape(args[1], dtypes.Int32, "indices")
	if err != nil {
		return nil, err
	}
	updatesShape, err := makeScatterShape(args[2], dtypes.Float32, "updates")
	if err != nil {
		return nil, err
	}
	if err := validateScatter(operandShape, indicesShape, updatesShape, cfg); err != nil {
		return nil, err
	}
	return []ir.Element{args[0]}, nil
}

func evalScatter(scatterFn func(compute.Function) scatterFunc) elements.FuncBuiltin {
	return func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		cfg, err := parseScatterConfig(genArgs[0], genArgs[1], genArgs[2], genArgs[3])
		if err != nil {
			return nil, err
		}
		indicesAreSorted, err := env.Engine().EvalCond(env.ExprEval(), genArgs[4])
		if err != nil {
			return nil, err
		}
		uniqueIndices, err := env.Engine().EvalCond(env.ExprEval(), genArgs[5])
		if err != nil {
			return nil, err
		}
		mat := builtin.Materialiser(env)
		operandNode, operandShape, err := materialise.ElementWithShape(mat, args[0])
		if err != nil {
			return nil, err
		}
		indicesNode, indicesShape, err := materialise.ElementWithShape(mat, args[1])
		if err != nil {
			return nil, err
		}
		updatesNode, updatesShape, err := materialise.ElementWithShape(mat, args[2])
		if err != nil {
			return nil, err
		}
		if err := validateScatter(operandShape, indicesShape, updatesShape, cfg); err != nil {
			return nil, err
		}
		op, err := scatterFn(env.Engine().Graph())(
			operandNode,
			indicesNode,
			updatesNode,
			cfg.indexVectorAxis,
			cfg.updateWindowAxes,
			cfg.insertedWindowAxes,
			cfg.scatterAxesToOperandAxes,
			indicesAreSorted,
			uniqueIndices,
		)
		if err != nil {
			return nil, err
		}
		return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
	}
}
