// Copyright 2026 Google LLC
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

package shape_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/shape/testdata"
	"github.com/gx-org/gx/stdlib"
)

func TestShape(t *testing.T) {
	testbuild.RunFactory(t, []importers.Importer{
		stdlib.Importer(),
	}, testbuild.CompEval(
		testdata.Sources,
	))
	testbuild.RunFactory(t, []importers.Importer{
		stdlib.Importer(),
	}, testdata.Sources)
}

func lookupShapeBuiltin(t *testing.T, name string) (elements.FuncBuiltin, *engine.Env) {
	t.Helper()
	pkg, err := builder.New(stdlib.Importer()).Build("shape")
	if err != nil {
		t.Fatalf("builder.Build(shape): %v", err)
	}
	fn, ok := pkg.IR().FindFunc(name).(*ir.FuncBuiltin)
	if !ok {
		t.Fatalf("%s is %T, want *ir.FuncBuiltin", name, pkg.IR().FindFunc(name))
	}
	impl, ok := fn.Impl.Implementation().(elements.FuncBuiltin)
	if !ok {
		t.Fatalf("%s impl is %T, want elements.FuncBuiltin", name, fn.Impl.Implementation())
	}
	env := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator {
		return testEvaluator{file: fn.File()}
	}, nil)
	return impl, env
}

type testConstantElement struct {
	engine.NumericalElement
	cst engine.Constant
}

func (c testConstantElement) Type() ir.Type             { return c.cst.Type() }
func (c testConstantElement) Constant() engine.Constant { return c.cst }
func (c testConstantElement) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	return c.cst.Expr(ev, src)
}
func (c testConstantElement) SourceString(from *ir.File) string {
	return c.cst.SourceString(from)
}

func intConst(t *testing.T, v int) engine.ConstantElement {
	t.Helper()
	cst, err := numbers.NewConstant(ir.IntType(), v)
	if err != nil {
		t.Fatalf("numbers.NewConstant(%d): %v", v, err)
	}
	return testConstantElement{cst: cst}
}

func intConstSlice(t *testing.T, dims ...int) *elements.Slice {
	t.Helper()
	elts := make([]ir.Element, len(dims))
	for i, d := range dims {
		elts[i] = intConst(t, d)
	}
	s, err := elements.NewSlice(ir.IntSliceType(), elts)
	if err != nil {
		t.Fatalf("elements.NewSlice(%v): %v", dims, err)
	}
	return s
}

func shapeSliceSlice(t *testing.T, elts ...ir.Element) *elements.Slice {
	t.Helper()
	typ := &ir.SliceType{
		BaseType: ir.BaseType[ast.Expr]{Src: &ast.ArrayType{}},
		DType:    ir.TypeExpr(nil, ir.IntType()),
		Rank:     2,
	}
	s, err := elements.NewSlice(typ, elts)
	if err != nil {
		t.Fatalf("elements.NewSlice([][]int): %v", err)
	}
	return s
}

func TestGatherAxisUnknownShapes(t *testing.T) {
	gatherAxis, env := lookupShapeBuiltin(t, "GatherAxis")
	call := &ir.FuncCallExpr{Src: &ast.CallExpr{}}

	s4 := intConstSlice(t, 4)
	s21 := intConstSlice(t, 2, 1)
	dynRank := unknownSlice(t, elements.Unknown())
	tupleDynRank := unknownSlice(t, tupleUndef{})
	unpackedTuple := unknownSlice(t, intConst(t, 2), tupleUndef{})
	unknownRank0 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 0)})
	unknownRank1 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 1)})
	unknownRank2 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 2)})

	cases := []struct {
		name    string
		input   ir.Element
		indices ir.Element
	}{
		{name: "input_unknown", input: elements.Unknown(), indices: s21},
		{name: "indices_unknown", input: s4, indices: elements.Unknown()},
		{name: "input_slice_contains_unknown", input: dynRank, indices: s21},
		{name: "indices_slice_contains_unknown", input: s4, indices: dynRank},
		{name: "input_unknown_shaper_rank1", input: unknownRank1, indices: s21},
		{name: "input_unknown_shaper_rank2", input: unknownRank2, indices: s21},
		{name: "indices_unknown_shaper_rank0", input: s4, indices: unknownRank0},
		{name: "indices_unknown_shaper_rank2", input: s4, indices: unknownRank2},
		{name: "input_tuple_undef", input: tupleDynRank, indices: s21},
		{name: "input_unpacked_tuple_undef", input: unpackedTuple, indices: s21},
		{name: "indices_tuple_undef", input: s4, indices: tupleDynRank},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := gatherAxis(env, call, nil, nil, nil, []ir.Element{tc.input, tc.indices})
			if !undef.Is(err) {
				t.Fatalf("GatherAxis(%v, %v) = (%v, %v), want undef", tc.input, tc.indices, got, err)
			}
		})
	}

	t.Run("concrete_ok", func(t *testing.T) {
		got, err := gatherAxis(env, call, nil, nil, nil, []ir.Element{s4, s21})
		if err != nil {
			t.Fatalf("GatherAxis(%v, %v) unexpected error: %v", s4, s21, err)
		}
		if len(got) != 1 {
			t.Fatalf("GatherAxis(%v, %v) returned %d elements, want 1", s4, s21, len(got))
		}
	})
}

func TestConcatAxisUnknownShapes(t *testing.T) {
	concatAxis, env := lookupShapeBuiltin(t, "ConcatAxis")
	call := &ir.FuncCallExpr{Src: &ast.CallExpr{}}

	axis0 := intConst(t, 0)
	s23 := intConstSlice(t, 2, 3)
	dynRank := unknownSlice(t, elements.Unknown())
	tupleDynRank := unknownSlice(t, tupleUndef{})
	unpackedTuple := unknownSlice(t, intConst(t, 2), tupleUndef{})
	unknownRank0 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 0)})
	unknownRank1 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 1)})
	unknownRank2 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 2)})

	cases := []struct {
		name      string
		axis      ir.Element
		allShapes ir.Element
	}{
		{name: "shapes_unknown", axis: axis0, allShapes: elements.Unknown()},
		{name: "axis_unknown", axis: elements.Unknown(), allShapes: shapeSliceSlice(t, s23, s23)},
		{name: "first_unknown", axis: axis0, allShapes: shapeSliceSlice(t, elements.Unknown(), s23)},
		{name: "second_unknown", axis: axis0, allShapes: shapeSliceSlice(t, s23, elements.Unknown())},
		{name: "first_slice_contains_unknown", axis: axis0, allShapes: shapeSliceSlice(t, dynRank, s23)},
		{name: "second_slice_contains_unknown", axis: axis0, allShapes: shapeSliceSlice(t, s23, dynRank)},
		{name: "first_unknown_shaper_rank1", axis: axis0, allShapes: shapeSliceSlice(t, unknownRank1, s23)},
		{name: "first_unknown_shaper_rank2", axis: axis0, allShapes: shapeSliceSlice(t, unknownRank2, s23)},
		{name: "second_unknown_shaper_rank0", axis: axis0, allShapes: shapeSliceSlice(t, s23, unknownRank0)},
		{name: "second_unknown_shaper_rank2", axis: axis0, allShapes: shapeSliceSlice(t, s23, unknownRank2)},
		{name: "outer_tuple_undef", axis: axis0, allShapes: shapeSliceSlice(t, tupleUndef{})},
		{name: "first_tuple_undef", axis: axis0, allShapes: shapeSliceSlice(t, tupleDynRank, s23)},
		{name: "second_tuple_undef", axis: axis0, allShapes: shapeSliceSlice(t, s23, tupleDynRank)},
		{name: "second_unpacked_tuple_undef", axis: axis0, allShapes: shapeSliceSlice(t, s23, unpackedTuple)},
		{name: "first_non_numerical_element", axis: axis0, allShapes: shapeSliceSlice(t, intSlice(t, 2, 3), s23)},
		{name: "second_non_numerical_element", axis: axis0, allShapes: shapeSliceSlice(t, s23, intSlice(t, 2, 3))},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := concatAxis(env, call, nil, nil, nil, []ir.Element{tc.axis, tc.allShapes})
			if !undef.Is(err) {
				t.Fatalf("ConcatAxis(%v, %v) = (%v, %v), want undef", tc.axis, tc.allShapes, got, err)
			}
		})
	}

	t.Run("concrete_single_ok", func(t *testing.T) {
		got, err := concatAxis(env, call, nil, nil, nil, []ir.Element{axis0, shapeSliceSlice(t, s23)})
		if err != nil {
			t.Fatalf("ConcatAxis(0, {{2, 3}}) unexpected error: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("ConcatAxis(0, {{2, 3}}) returned %d elements, want 1", len(got))
		}
	})

	t.Run("negative_axis_error", func(t *testing.T) {
		got, err := concatAxis(env, call, nil, nil, nil, []ir.Element{intConst(t, -1), shapeSliceSlice(t, s23, s23)})
		if err == nil || !strings.Contains(err.Error(), "concat axis -1 out of bound") {
			t.Fatalf("ConcatAxis(-1, ...) = (%v, %v), want out of bound error", got, err)
		}
	})
}

func TestReverseAxesUnknownShapes(t *testing.T) {
	reverseAxes, env := lookupShapeBuiltin(t, "ReverseAxes")
	call := &ir.FuncCallExpr{Src: &ast.CallExpr{}}

	dynRank := unknownSlice(t, elements.Unknown())
	unpackedUnknown := unknownSlice(t, intConst(t, 2), elements.Unknown())
	tupleDynRank := unknownSlice(t, tupleUndef{})
	unpackedTuple := unknownSlice(t, intConst(t, 2), tupleUndef{})
	unknownRank0 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 0)})
	unknownRank1 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 1)})
	unknownRank2 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 2)})

	undefCases := []struct {
		name string
		axes ir.Element
	}{
		{name: "unknown", axes: elements.Unknown()},
		{name: "wrapped_unknown", axes: underWrapper{elements.Unknown()}},
		{name: "slice_contains_unknown", axes: dynRank},
		{name: "unpacked_unknown", axes: unpackedUnknown},
		{name: "wrapped_slice_contains_unknown", axes: underWrapper{dynRank}},
		{name: "unknown_shaper_rank0", axes: unknownRank0},
		{name: "unknown_shaper_rank1", axes: unknownRank1},
		{name: "unknown_shaper_rank2", axes: unknownRank2},
		{name: "tuple_undef", axes: tupleDynRank},
		{name: "unpacked_tuple_undef", axes: unpackedTuple},
	}

	for _, tc := range undefCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := reverseAxes(env, call, nil, nil, nil, []ir.Element{tc.axes})
			if !undef.Is(err) {
				t.Fatalf("ReverseAxes(%v) = (%v, %v), want undef", tc.axes, got, err)
			}
		})
	}

	okCases := []struct {
		name string
		axes ir.Element
		want []int
	}{
		{name: "concrete_ok", axes: intConstSlice(t, 2, 3, 4), want: []int{4, 3, 2}},
		{name: "wrapped_concrete_ok", axes: underWrapper{intConstSlice(t, 2, 3, 4)}, want: []int{4, 3, 2}},
		{name: "empty_ok", axes: intConstSlice(t), want: []int{}},
	}

	for _, tc := range okCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := reverseAxes(env, call, nil, nil, nil, []ir.Element{tc.axes})
			if err != nil {
				t.Fatalf("ReverseAxes(%v) unexpected error: %v", tc.axes, err)
			}
			if len(got) != 1 {
				t.Fatalf("ReverseAxes(%v) returned %d elements, want 1", tc.axes, len(got))
			}
			gotDims, err := elements.Map(elements.IntFromElement, got[0])
			if err != nil {
				t.Fatalf("elements.Map(IntFromElement, %v) unexpected error: %v", got[0], err)
			}
			if !slices.Equal(gotDims, tc.want) {
				t.Fatalf("ReverseAxes(%v) = %v, want %v", tc.axes, gotDims, tc.want)
			}
		})
	}
}
