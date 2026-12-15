package shape

import (
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func dimValue(el ir.Element, axis int, kind string) (int, bool, error) {
	dim, err := elements.IntFromElement(el)
	if err != nil {
		if undef.Is(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if dim < 0 {
		return 0, false, ir.CompileErrorF("shape.BroadcastInDim: %s axis %d has negative length %d", kind, axis, dim)
	}
	return dim, true, nil
}

func broadcastInDimShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	srcSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	dstSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	axesSlice, err := coreiface.CastIfDef[*elements.Slice](args[2])
	if err != nil {
		return nil, err
	}
	eval := env.ExprEval()
	srcRank, err := srcSlice.Length(eval)
	if err != nil {
		return nil, err
	}
	dstRank, err := dstSlice.Length(eval)
	if err != nil {
		return nil, err
	}
	axesRank, err := axesSlice.Length(eval)
	if err != nil {
		return nil, err
	}
	if dstRank < srcRank {
		return nil, ir.CompileErrorF("shape.BroadcastInDim: target rank %d cannot be less than source rank %d", dstRank, srcRank)
	}
	if axesRank != srcRank {
		return nil, ir.CompileErrorF("shape.BroadcastInDim: len(axes)=%d does not match source rank %d", axesRank, srcRank)
	}

	dstElts := dstSlice.Elements()
	for j, dstEl := range dstElts {
		if _, _, err := dimValue(dstEl, j, "target"); err != nil {
			return nil, err
		}
	}

	axes, err := coreiface.MapSlice(elements.IntFromElement, axesSlice.Elements())
	if err != nil {
		return nil, err
	}

	srcElts := srcSlice.Elements()
	hasUnresolved := false
	for i, dstAxis := range axes {
		if dstAxis < 0 || dstAxis >= dstRank {
			return nil, ir.CompileErrorF("shape.BroadcastInDim: broadcast axis %d out of range [0, %d) for target rank %d", dstAxis, dstRank, dstRank)
		}
		if i > 0 && dstAxis == axes[i-1] {
			return nil, ir.CompileErrorF("shape.BroadcastInDim: duplicate broadcast axis %d", dstAxis)
		}
		if i > 0 && dstAxis < axes[i-1] {
			return nil, ir.CompileErrorF("shape.BroadcastInDim: broadcast axes %v must be strictly increasing", axes)
		}

		srcEl := srcElts[i]
		srcDim, srcOk, err := dimValue(srcEl, i, "source")
		if err != nil {
			return nil, err
		}
		if srcOk && srcDim == 1 {
			continue
		}

		dstEl := dstElts[dstAxis]
		dstDim, dstOk, err := dimValue(dstEl, dstAxis, "target")
		if err != nil {
			return nil, err
		}
		if srcOk && dstOk {
			if srcDim != dstDim {
				return nil, ir.CompileErrorF("shape.BroadcastInDim: cannot broadcast source axis %d of length %d to target axis %d of length %d", i, srcDim, dstAxis, dstDim)
			}
			continue
		}

		same, err := cmp.Equal(eval, srcEl, dstEl)
		if err != nil {
			return nil, err
		}
		if !same {
			hasUnresolved = true
		}
	}
	if hasUnresolved {
		return nil, undef.Err()
	}
	return builtin.ToShapeResult(dstElts...)
}

func evalBroadcastInDim(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	dstDims, err := elements.AxesFromElement(genArgs[0])
	if err != nil {
		return nil, err
	}
	axes, err := elements.AxesFromElement(genArgs[1])
	if err != nil {
		return nil, err
	}
	for i, dim := range dstDims {
		if dim < 0 {
			return nil, ir.CompileErrorF("shape.BroadcastInDim: target axis %d has negative length %d", i, dim)
		}
	}
	mat := builtin.Materialiser(env)
	x, xShape, err := materialise.ElementWithShape(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().BroadcastInDim(x, shapes.Make(xShape.DType, dstDims...), axes)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
