package shape

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func transposeAxesShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	shapeSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	permSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	perm, err := coreiface.MapSlice(elements.IntFromElement, permSlice.Elements())
	if err != nil {
		return nil, err
	}
	rank, err := shapeSlice.Length(env.ExprEval())
	if err != nil {
		return nil, err
	}
	if len(perm) != rank {
		return nil, ir.CompileErrorF("shape.TransposeAxes: len(perm)=%d does not match operand rank %d", len(perm), rank)
	}
	seen := make([]bool, rank)
	outDims := make([]ir.Element, rank)
	shapeElts := shapeSlice.Elements()
	for i, axis := range perm {
		if axis < 0 || axis >= rank {
			return nil, outOfBoundAxis(env, call, shapeSlice, axis, "transpose")
		}
		if seen[axis] {
			return nil, ir.CompileErrorF("duplicate transpose axis %d", axis)
		}
		seen[axis] = true
		outDims[i] = shapeElts[axis]
	}
	return builtin.ToShapeResult(outDims...)
}

func evalTransposeAxes(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	perm, err := elements.Map(elements.IntFromElement, genArgs[0])
	if err != nil {
		return nil, err
	}
	// gobackend's ExecuteTranspose returns early on rank-0 tensors without copying to output.
	if len(perm) == 0 {
		return []ir.Element{args[0]}, nil
	}
	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().Transpose(x, perm...)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
