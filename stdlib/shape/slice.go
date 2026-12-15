package shape

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func sliceShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	shapeSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	startsSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	limitsSlice, err := coreiface.CastIfDef[*elements.Slice](args[2])
	if err != nil {
		return nil, err
	}
	stridesSlice, err := coreiface.CastIfDef[*elements.Slice](args[3])
	if err != nil {
		return nil, err
	}
	rank := shapeSlice.Len()
	if startsSlice.Len() != rank {
		return nil, ir.CompileErrorF("shape.Slice: len(starts)=%d does not match operand rank %d", startsSlice.Len(), rank)
	}
	if limitsSlice.Len() != rank {
		return nil, ir.CompileErrorF("shape.Slice: len(limits)=%d does not match operand rank %d", limitsSlice.Len(), rank)
	}
	if stridesSlice.Len() != 0 && stridesSlice.Len() != rank {
		return nil, ir.CompileErrorF("shape.Slice: len(strides)=%d does not match operand rank %d", stridesSlice.Len(), rank)
	}

	outDims := make([]ir.Element, rank)
	hasUnresolved := false
	for i := range rank {
		stride := 1
		if stridesSlice.Len() > 0 {
			stride, err = elements.IntFromElement(stridesSlice.Elements()[i])
			if undef.Is(err) {
				hasUnresolved = true
				continue
			}
			if err != nil {
				return nil, err
			}
			if stride <= 0 {
				return nil, ir.CompileErrorF("shape.Slice: stride[%d]=%d must be positive", i, stride)
			}
		}

		start, err := elements.IntFromElement(startsSlice.Elements()[i])
		if undef.Is(err) {
			hasUnresolved = true
			continue
		}
		if err != nil {
			return nil, err
		}
		if start < 0 {
			return nil, ir.CompileErrorF("shape.Slice: start[%d]=%d must be non-negative", i, start)
		}

		shapeEl := shapeSlice.Elements()[i]
		limitEl := limitsSlice.Elements()[i]
		dim, dimErr := elements.IntFromElement(shapeEl)
		if dimErr != nil && !undef.Is(dimErr) {
			return nil, dimErr
		}
		limit, limErr := elements.IntFromElement(limitEl)
		if limErr != nil && !undef.Is(limErr) {
			return nil, limErr
		}
		if limErr == nil && limit < start {
			return nil, ir.CompileErrorF("shape.Slice: limit[%d]=%d must be >= start[%d]=%d", i, limit, i, start)
		}
		if dimErr != nil || limErr != nil {
			if start == 0 && stride == 1 {
				same, eqErr := cmp.Equal(env.ExprEval(), shapeEl, limitEl)
				if eqErr != nil {
					return nil, eqErr
				}
				if same {
					outDims[i] = shapeEl
					continue
				}
			}
			hasUnresolved = true
			continue
		}
		if dim < 0 {
			return nil, ir.CompileErrorF("shape.Slice: operand axis %d has invalid size %d", i, dim)
		}
		if start > dim {
			return nil, ir.CompileErrorF("shape.Slice: start[%d]=%d out of bounds for axis %d with size %d", i, start, i, dim)
		}
		if limit > dim {
			return nil, ir.CompileErrorF("shape.Slice: limit[%d]=%d out of bounds for axis %d (start=%d, size=%d)", i, limit, i, start, dim)
		}

		outDim := (limit - start + stride - 1) / stride
		outEl, err := numbers.NewElement(env, ir.IntType(), outDim)
		if err != nil {
			return nil, err
		}
		outDims[i] = outEl
	}
	if hasUnresolved {
		return nil, undef.Err()
	}
	return builtin.ToShapeResult(outDims...)
}

func evalSlice(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	starts, err := elements.Map(elements.IntFromElement, genArgs[0])
	if err != nil {
		return nil, err
	}
	limits, err := elements.Map(elements.IntFromElement, genArgs[1])
	if err != nil {
		return nil, err
	}
	strides, err := elements.Map(elements.IntFromElement, genArgs[2])
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	xNode, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().Slice(xNode, starts, limits, strides)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
