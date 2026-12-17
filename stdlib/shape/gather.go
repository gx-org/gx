// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package shape

import (
	"fmt"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func gatherAxis(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) (_ []ir.Element, err error) {
	eval := env.ExprEval()
	inputSlice, err := coreiface.ConcreteSlice(eval, args[0])
	if err != nil {
		return nil, err
	}
	input := inputSlice.Elements()
	indicesSlice, err := coreiface.ConcreteSlice(eval, args[1])
	if err != nil {
		return nil, err
	}
	indices := indicesSlice.Elements()
	if len(indices) < 1 {
		return nil, ir.CompileErrorF("expect indices to have at least one axis but got zero")
	}
	if len(indices) > 2 {
		return nil, ir.CompileErrorF("expect indices to have maximum 2 axes but got %d", len(indices))
	}
	numPositions := 1
	if len(indices) == 2 {
		numPositions, err = elements.IntFromElement(indices[1])
		if err != nil {
			return nil, err
		}
		if numPositions < 0 {
			return nil, ir.CompileErrorF("expect indices last axis length to be non-negative but got %d", numPositions)
		}
	}
	out := []ir.Element{indices[0]}
	if numPositions > len(input) {
		from := env.File()
		return nil, ir.CompileErrorF("cannot specify %s position(s) with %d axis indices (in %s) to specify values in input array of %d axis length(s)", ir.SourceString(from, indices[0]), numPositions, builtin.ToShapeString(from, indices), len(input))
	}
	out = append(out, input[numPositions:]...)
	return builtin.ToShapeResult(out...)
}

func evalGather(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	inputShape, err := elements.Map(elements.IntFromElement, genArgs[0])
	if err != nil {
		return nil, err
	}
	indicesShape, err := elements.Map(elements.IntFromElement, genArgs[1])
	if err != nil {
		return nil, err
	}
	paramsRank := len(inputShape)
	indicesRank := len(indicesShape)
	indexedSubRank := indicesShape[indicesRank-1] // N from documentation.
	slicesSubRank := paramsRank - indexedSubRank  // S from documentation, the slices dimensions.
	if slicesSubRank < 0 {
		return nil, fmt.Errorf("Gather params are \"over-indexed\": params has only rank %d and "+
			"indexed rank is %d (last dimension of indices)", paramsRank, indexedSubRank)
	}
	outputSubRank := indicesRank - 1

	// * indexVectorDim is always the last one.
	indexVectorDim := indicesRank - 1
	// * startIndexMap is sequential and sorted
	startIndexMap := make([]int, indexedSubRank)
	for ii := 0; ii < indexedSubRank; ii++ {
		startIndexMap[ii] = ii
	}
	// * sliceSizes are 1 everywhere but on the sliced dimensions.
	// * collapsedSliceDims is set to collapse all dimensions set to 1.
	sliceSizes := make([]int, paramsRank)
	collapsedSliceDims := make([]int, indexedSubRank)
	for ii := 0; ii < paramsRank; ii++ {
		if ii < indexedSubRank {
			sliceSizes[ii] = 1
			collapsedSliceDims[ii] = ii
		} else {
			sliceSizes[ii] = inputShape[ii]
		}
	}
	// * offsetDims are the dimensions indexed.
	offsetDims := make([]int, paramsRank-indexedSubRank)
	for ii := range offsetDims {
		offsetDims[ii] = outputSubRank + ii
	}

	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	indicesNode, err := materialise.Element(mat, args[1])
	if err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.Gather(x, indicesNode, indexVectorDim, offsetDims, collapsedSliceDims, startIndexMap, sliceSizes, false)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}

func sliceIfDef(el ir.Element) ([]ir.Element, error) {
	sl, err := coreiface.CastIfDef[*elements.Slice](el)
	if err != nil {
		return nil, err
	}
	return sl.Elements(), nil
}

func intsIfDef(el ir.Element) ([]int, error) {
	elts, err := sliceIfDef(el)
	if err != nil {
		return nil, err
	}
	return coreiface.MapSlice(elements.IntFromElement, elts)
}

func validateSortedUniqueAxes(axes []int, rank int, name, rankName string) (map[int]bool, error) {
	seen := make(map[int]bool, len(axes))
	for i, axis := range axes {
		if axis < 0 || axis >= rank {
			return nil, ir.CompileErrorF("%s axis %d out of range [0, %d) for %s of rank %d", name, axis, rank, rankName, rank)
		}
		if seen[axis] {
			return nil, ir.CompileErrorF("%s axis %d specified more than once", name, axis)
		}
		if i > 0 && axis < axes[i-1] {
			return nil, ir.CompileErrorF("%s must be sorted in ascending order, got %v", name, axes)
		}
		seen[axis] = true
	}
	return seen, nil
}

func gatherSlicesShape(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	input, err := sliceIfDef(args[0])
	if err != nil {
		return nil, err
	}
	indices, err := sliceIfDef(args[1])
	if err != nil {
		return nil, err
	}
	indexVectorAxis, err := elements.IntFromElement(args[2])
	if err != nil {
		return nil, err
	}
	offsetOutputAxes, err := intsIfDef(args[3])
	if err != nil {
		return nil, err
	}
	collapsedSliceAxes, err := intsIfDef(args[4])
	if err != nil {
		return nil, err
	}
	startIndexMap, err := intsIfDef(args[5])
	if err != nil {
		return nil, err
	}
	sliceSizeElts, err := sliceIfDef(args[6])
	if err != nil {
		return nil, err
	}

	operandRank := len(input)
	if operandRank == 0 {
		return nil, ir.CompileErrorF("GatherSlices requires a non-scalar operand")
	}
	indicesRank := len(indices)
	if indexVectorAxis < 0 || indexVectorAxis > indicesRank {
		return nil, ir.CompileErrorF("indexVectorAxis %d out of range [0, %d] for indices of rank %d", indexVectorAxis, indicesRank, indicesRank)
	}

	collapsedSet, err := validateSortedUniqueAxes(collapsedSliceAxes, operandRank, "collapsedSliceAxes", "operand")
	if err != nil {
		return nil, err
	}

	if len(sliceSizeElts) != operandRank {
		return nil, ir.CompileErrorF("sliceSizes length (%d) must match operand rank (%d)", len(sliceSizeElts), operandRank)
	}
	if len(collapsedSliceAxes)+len(offsetOutputAxes) != operandRank {
		return nil, ir.CompileErrorF("len(collapsedSliceAxes) (%d) + len(offsetOutputAxes) (%d) must equal operand rank (%d)", len(collapsedSliceAxes), len(offsetOutputAxes), operandRank)
	}

	for axis, sliceSizeEl := range sliceSizeElts {
		sz, err := elements.IntFromElement(sliceSizeEl)
		if undef.Is(err) {
			if collapsedSet[axis] {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if sz < 0 {
			return nil, ir.CompileErrorF("sliceSize %d for axis %d must be non-negative", sz, axis)
		}
		if collapsedSet[axis] && sz != 1 {
			return nil, ir.CompileErrorF("collapsed slice axis %d must have sliceSize 1, got %d", axis, sz)
		}
		opDim, err := elements.IntFromElement(input[axis])
		if err != nil {
			if undef.Is(err) {
				continue
			}
			return nil, err
		}
		if sz > opDim {
			return nil, ir.CompileErrorF("sliceSize %d for axis %d exceeds operand dimension %d", sz, axis, opDim)
		}
	}

	indexVectorSize := 1
	if indexVectorAxis < indicesRank {
		indexVectorSize, err = elements.IntFromElement(indices[indexVectorAxis])
		if err != nil {
			return nil, err
		}
	}
	if len(startIndexMap) != indexVectorSize {
		return nil, ir.CompileErrorF("startIndexMap length (%d) must match index vector size (%d)", len(startIndexMap), indexVectorSize)
	}
	startIndexSet := make(map[int]bool, len(startIndexMap))
	for idx, operandAxis := range startIndexMap {
		if operandAxis < 0 || operandAxis >= operandRank {
			return nil, ir.CompileErrorF("startIndexMap[%d] = %d out of range [0, %d) for operand of rank %d", idx, operandAxis, operandRank, operandRank)
		}
		if startIndexSet[operandAxis] {
			return nil, ir.CompileErrorF("startIndexMap axis %d specified more than once", operandAxis)
		}
		startIndexSet[operandAxis] = true
	}

	batchRank := indicesRank
	if indexVectorAxis < indicesRank {
		batchRank--
	}
	outputRank := batchRank + len(offsetOutputAxes)
	offsetSet, err := validateSortedUniqueAxes(offsetOutputAxes, outputRank, "offsetOutputAxes", "output")
	if err != nil {
		return nil, err
	}

	offsetDims := make([]ir.Element, 0, len(offsetOutputAxes))
	for axis, sliceSizeEl := range sliceSizeElts {
		if collapsedSet[axis] {
			continue
		}
		offsetDims = append(offsetDims, sliceSizeEl)
	}
	out := make([]ir.Element, outputRank)
	offsetIdx, batchIdx := 0, 0
	for axis := range outputRank {
		if offsetSet[axis] {
			out[axis] = offsetDims[offsetIdx]
			offsetIdx++
		} else {
			if batchIdx == indexVectorAxis {
				batchIdx++
			}
			out[axis] = indices[batchIdx]
			batchIdx++
		}
	}
	return builtin.ToShapeResult(out...)
}

// evalGatherSlices evaluates a GatherSlices op.
// Generic arguments:
//
//	0: IndexVectorAxis int
//	1: OffsetOutputAxes []int
//	2: CollapsedSliceAxes []int
//	3: StartIndexMap []int
//	4: SliceSizes []int
//	5: IndicesAreSorted bool
//	6: InputShape []int
//	7: IndicesShape []int
//	8: T dtype.Nums
//	9: I dtype.Ints
//
// Arguments:
//
//	0: x [InputShape...]T
//	1: indices [IndicesShape...]I
func evalGatherSlices(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	indexVectorAxis, err := elements.IntFromElement(genArgs[0])
	if err != nil {
		return nil, err
	}
	offsetOutputAxes, err := intsIfDef(genArgs[1])
	if err != nil {
		return nil, err
	}
	collapsedSliceAxes, err := intsIfDef(genArgs[2])
	if err != nil {
		return nil, err
	}
	startIndexMap, err := intsIfDef(genArgs[3])
	if err != nil {
		return nil, err
	}
	sliceSizes, err := intsIfDef(genArgs[4])
	if err != nil {
		return nil, err
	}
	indicesAreSorted, err := env.Engine().EvalCond(env.ExprEval(), genArgs[5])
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	indicesNode, err := materialise.Element(mat, args[1])
	if err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.Gather(x, indicesNode, indexVectorAxis, offsetOutputAxes, collapsedSliceAxes, startIndexMap, sliceSizes, indicesAreSorted)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
