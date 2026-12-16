package shape

import (
	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func validateDynamicUpdateSliceShapes(operandDims, updateDims []int) error {
	if len(operandDims) != len(updateDims) {
		return errors.Errorf("DynamicUpdateSlice requires operand and update to have the same rank (got %d and %d)", len(operandDims), len(updateDims))
	}
	for axis, operandDim := range operandDims {
		if updateDims[axis] > operandDim {
			return errors.Errorf("DynamicUpdateSlice update axis %d length (%d) exceeds operand axis length (%d)", axis, updateDims[axis], operandDim)
		}
	}
	return nil
}

func checkDynamicUpdateSliceShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	operandDims, err := elements.AxesFromElement(args[0])
	if err != nil {
		return nil, err
	}
	updateDims, err := elements.AxesFromElement(args[1])
	if err != nil {
		return nil, err
	}
	if err := validateDynamicUpdateSliceShapes(operandDims, updateDims); err != nil {
		return nil, ir.CompileErrorF("%v", err)
	}
	return []ir.Element{args[0]}, nil
}

func evalDynamicUpdateSlice(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	materialiser := builtin.Materialiser(env)
	operandNode, operandShape, err := materialise.ElementWithShape(materialiser, args[0])
	if err != nil {
		return nil, err
	}
	updateNode, updateShape, err := materialise.ElementWithShape(materialiser, args[1])
	if err != nil {
		return nil, err
	}
	if err := validateDynamicUpdateSliceShapes(operandShape.Dimensions, updateShape.Dimensions); err != nil {
		return nil, err
	}
	startsSlice, err := elements.SliceFromElement(args[2])
	if err != nil {
		return nil, err
	}
	startNodes, err := materialise.All(materialiser, startsSlice.Elements())
	if err != nil {
		return nil, err
	}
	if len(startNodes) != operandShape.Rank() {
		return nil, errors.Errorf("DynamicUpdateSlice requires %d start indices for rank-%d operand (got %d)", operandShape.Rank(), operandShape.Rank(), len(startNodes))
	}
	resultNode, err := env.Engine().Graph().DynamicUpdateSlice(operandNode, updateNode, startNodes)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), materialiser, resultNode, fType.Results.Type())
}
