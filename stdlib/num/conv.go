package num

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"google3/third_party/golang/github_com/gomlx/compute/v/v0/shapeinference/shapeinference"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

type convGeneralConfig struct {
	axes              compute.ConvolveAxesConfig
	strides           []int
	paddings          [][2]int
	inputDilations    []int
	kernelDilations   []int
	channelGroupCount int
	batchGroupCount   int
}

func optionalIntSliceFromElement(el ir.Element) ([]int, error) {
	vals, err := elements.AxesFromElement(el)
	if err != nil || len(vals) == 0 {
		return nil, err
	}
	return vals, nil
}

func paddingsFromElement(el ir.Element) ([][2]int, error) {
	sl, err := coreiface.CastIfDef[*elements.Slice](el)
	if err != nil {
		return nil, err
	}
	if sl.Len() == 0 {
		return nil, nil
	}
	out := make([][2]int, sl.Len())
	for i, elem := range sl.Elements() {
		pair, err := elements.AxesFromElement(elem)
		if err != nil {
			return nil, err
		}
		if len(pair) != 2 {
			return nil, ir.CompileErrorF("ConvGeneral: paddings[%d] must have 2 elements [low, high], got %d", i, len(pair))
		}
		out[i] = [2]int{pair[0], pair[1]}
	}
	return out, nil
}

func parseConvGeneralConfig(args []ir.Element) (convGeneralConfig, error) {
	inputAxes, err := elements.AxesFromElement(args[0])
	if err != nil {
		return convGeneralConfig{}, err
	}
	kernelAxes, err := elements.AxesFromElement(args[1])
	if err != nil {
		return convGeneralConfig{}, err
	}
	outputAxes, err := elements.AxesFromElement(args[2])
	if err != nil {
		return convGeneralConfig{}, err
	}
	if len(inputAxes) < 3 {
		return convGeneralConfig{}, ir.CompileErrorF(
			"ConvGeneral: InputAxes must have at least 3 elements [batch, channels, spatial...], got %v", inputAxes)
	}
	if len(kernelAxes) < 3 {
		return convGeneralConfig{}, ir.CompileErrorF(
			"ConvGeneral: KernelAxes must have at least 3 elements [inputChannels, outputChannels, spatial...], got %v", kernelAxes)
	}
	if len(outputAxes) < 3 {
		return convGeneralConfig{}, ir.CompileErrorF(
			"ConvGeneral: OutputAxes must have at least 3 elements [batch, channels, spatial...], got %v", outputAxes)
	}
	strides, err := optionalIntSliceFromElement(args[3])
	if err != nil {
		return convGeneralConfig{}, err
	}
	paddings, err := paddingsFromElement(args[4])
	if err != nil {
		return convGeneralConfig{}, err
	}
	inputDilations, err := optionalIntSliceFromElement(args[5])
	if err != nil {
		return convGeneralConfig{}, err
	}
	kernelDilations, err := optionalIntSliceFromElement(args[6])
	if err != nil {
		return convGeneralConfig{}, err
	}
	channelGroupCount, err := elements.IntFromElement(args[7])
	if err != nil {
		return convGeneralConfig{}, err
	}
	batchGroupCount, err := elements.IntFromElement(args[8])
	if err != nil {
		return convGeneralConfig{}, err
	}
	return convGeneralConfig{
		axes: compute.ConvolveAxesConfig{
			InputBatch:           inputAxes[0],
			InputChannels:        inputAxes[1],
			InputSpatial:         inputAxes[2:],
			KernelInputChannels:  kernelAxes[0],
			KernelOutputChannels: kernelAxes[1],
			KernelSpatial:        kernelAxes[2:],
			OutputBatch:          outputAxes[0],
			OutputChannels:       outputAxes[1],
			OutputSpatial:        outputAxes[2:],
		},
		strides:           strides,
		paddings:          paddings,
		inputDilations:    inputDilations,
		kernelDilations:   kernelDilations,
		channelGroupCount: channelGroupCount,
		batchGroupCount:   batchGroupCount,
	}, nil
}

func checkAxisBounds(name string, rank int, axes ...int) error {
	for _, ax := range axes {
		if ax < 0 || ax >= rank {
			return ir.CompileErrorF("ConvGeneral: %s axis %d is out of bounds for rank %d", name, ax, rank)
		}
	}
	return nil
}

func defaultGroupCount(count int) int {
	if count == 0 {
		return 1
	}
	return count
}

func validateConvGeneral(inputRank, kernelRank int, cfg convGeneralConfig) error {
	if inputRank < 3 {
		return ir.CompileErrorF("ConvGeneral: input must have at least rank 3, got rank %d", inputRank)
	}
	if kernelRank != inputRank {
		return ir.CompileErrorF("ConvGeneral: input (rank %d) and kernel (rank %d) must have the same rank", inputRank, kernelRank)
	}
	if err := checkAxisBounds("InputAxes", inputRank, cfg.axes.InputBatch, cfg.axes.InputChannels); err != nil {
		return err
	}
	if err := checkAxisBounds("KernelAxes", inputRank, cfg.axes.KernelInputChannels, cfg.axes.KernelOutputChannels); err != nil {
		return err
	}
	if err := checkAxisBounds("OutputAxes", inputRank, cfg.axes.OutputBatch, cfg.axes.OutputChannels); err != nil {
		return err
	}
	if ch := defaultGroupCount(cfg.channelGroupCount); ch < 1 {
		return ir.CompileErrorF("ConvGeneral: channelGroupCount=%d must be >= 1", ch)
	}
	if bg := defaultGroupCount(cfg.batchGroupCount); bg < 1 {
		return ir.CompileErrorF("ConvGeneral: batchGroupCount=%d must be >= 1", bg)
	}
	return nil
}

func evalConvGeneralShape(env *engine.Env, call *ir.FuncCallExpr, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	inputSlice, err := coreiface.CastIfDef[*elements.Slice](args[0])
	if err != nil {
		return nil, err
	}
	inputRank, err := inputSlice.Length(env.ExprEval())
	if err != nil {
		return nil, err
	}
	kernelSlice, err := coreiface.CastIfDef[*elements.Slice](args[1])
	if err != nil {
		return nil, err
	}
	kernelRank, err := kernelSlice.Length(env.ExprEval())
	if err != nil {
		return nil, err
	}
	cfg, err := parseConvGeneralConfig(args[2:])
	if err != nil {
		return nil, err
	}
	if err := validateConvGeneral(inputRank, kernelRank, cfg); err != nil {
		return nil, err
	}
	inputDims, err := elements.AxesFromElement(inputSlice)
	if err != nil {
		return nil, err
	}
	kernelDims, err := elements.AxesFromElement(kernelSlice)
	if err != nil {
		return nil, err
	}
	for _, dim := range inputDims {
		if dim < 0 {
			return nil, ir.CompileErrorF("ConvGeneral: input shape %v contains negative dimension %d", inputDims, dim)
		}
	}
	for _, dim := range kernelDims {
		if dim < 0 {
			return nil, ir.CompileErrorF("ConvGeneral: kernel shape %v contains negative dimension %d", kernelDims, dim)
		}
	}
	outShape, err := shapeinference.ConvGeneral(
		shapes.Make(dtypes.Float32, inputDims...),
		shapes.Make(dtypes.Float32, kernelDims...),
		cfg.axes,
		cfg.strides,
		cfg.paddings,
		cfg.inputDilations,
		cfg.kernelDilations,
		defaultGroupCount(cfg.channelGroupCount),
		defaultGroupCount(cfg.batchGroupCount),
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

func evalConvGeneral(env *engine.Env, call *ir.FuncCallExpr, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	cfg, err := parseConvGeneralConfig(genArgs[:9])
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	input, inputShape, err := materialise.ElementWithShape(mat, args[0])
	if err != nil {
		return nil, err
	}
	kernel, kernelShape, err := materialise.ElementWithShape(mat, args[1])
	if err != nil {
		return nil, err
	}
	if err := validateConvGeneral(inputShape.Rank(), kernelShape.Rank(), cfg); err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.ConvGeneral(
		input,
		kernel,
		cfg.axes,
		cfg.strides,
		cfg.paddings,
		cfg.inputDilations,
		cfg.kernelDilations,
		cfg.channelGroupCount,
		cfg.batchGroupCount,
	)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, call.Type())
}
