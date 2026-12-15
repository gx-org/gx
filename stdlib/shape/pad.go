package shape

import (
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func padAxisFromRow(axis int, rowEl ir.Element) (compute.PadAxis, bool, error) {
	rowSlice, err := coreiface.CastIfDef[*elements.Slice](rowEl)
	if undef.Is(err) {
		return compute.PadAxis{}, true, nil
	}
	if err != nil {
		return compute.PadAxis{}, false, err
	}
	if rowSlice.Len() != 3 {
		return compute.PadAxis{}, false, ir.CompileErrorF("shape.Pad: config[%d] must have 3 elements {start, end, interior}, got %d", axis, rowSlice.Len())
	}
	var cfg compute.PadAxis
	targets := [3]*int{&cfg.Start, &cfg.End, &cfg.Interior}
	hasUndef := false
	for j, el := range rowSlice.Elements() {
		v, err := elements.IntFromElement(el)
		if undef.Is(err) {
			hasUndef = true
			continue
		}
		if err != nil {
			return compute.PadAxis{}, false, err
		}
		if j == 2 && v < 0 {
			return compute.PadAxis{}, false, ir.CompileErrorF("shape.Pad: config[%d] interior=%d must be non-negative", axis, v)
		}
		*targets[j] = v
	}
	return cfg, hasUndef, nil
}

func padShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	shapeSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	configSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	rank := shapeSlice.Len()
	if configSlice.Len() > rank {
		return nil, ir.CompileErrorF("shape.Pad: len(config)=%d exceeds operand rank %d", configSlice.Len(), rank)
	}

	shapeElts := shapeSlice.Elements()
	outDims := append([]ir.Element{}, shapeElts...)
	hasUnresolved := false
	for i := range rank {
		var cfg compute.PadAxis
		if i < configSlice.Len() {
			var rowUnresolved bool
			cfg, rowUnresolved, err = padAxisFromRow(i, configSlice.Elements()[i])
			if err != nil {
				return nil, err
			}
			if rowUnresolved {
				hasUnresolved = true
				continue
			}
		}

		dim, dimErr := elements.IntFromElement(shapeElts[i])
		if dimErr != nil && !undef.Is(dimErr) {
			return nil, dimErr
		}
		if dimErr != nil {
			if cfg.Start != 0 || cfg.End != 0 || cfg.Interior != 0 {
				hasUnresolved = true
			}
			continue
		}
		if dim < 0 {
			return nil, ir.CompileErrorF("shape.Pad: operand axis %d has invalid size %d", i, dim)
		}
		if i >= configSlice.Len() {
			continue
		}

		interiorPadding := 0
		if dim > 1 {
			interiorPadding = (dim - 1) * cfg.Interior
		}
		outDim := dim + interiorPadding + cfg.Start + cfg.End
		if outDim < 0 {
			return nil, ir.CompileErrorF("shape.Pad: output size %d for axis %d is negative (dim=%d, start=%d, end=%d, interior=%d)", outDim, i, dim, cfg.Start, cfg.End, cfg.Interior)
		}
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

func evalPad(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	configSlice, err := coreiface.CastIfDef[*elements.Slice](genArgs[0])
	if err != nil {
		return nil, err
	}
	axesConfig := make([]compute.PadAxis, configSlice.Len())
	for i, rowEl := range configSlice.Elements() {
		cfg, rowUnresolved, err := padAxisFromRow(i, rowEl)
		if err != nil {
			return nil, err
		}
		if rowUnresolved {
			return nil, undef.Err()
		}
		axesConfig[i] = cfg
	}

	mat := builtin.Materialiser(env)
	xNode, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	fillNode, err := materialise.Element(mat, args[1])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().Pad(xNode, fillNode, axesConfig...)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
