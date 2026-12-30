package elements_test

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type testInt int32

var _ ir.StringSourcer = testInt(0)

func (testInt) Type() ir.Type                  { return ir.Int32Type() }
func (v testInt) SourceString(*ir.File) string { return strconv.Itoa(int(v)) }
func (v testInt) String() string               { return strconv.Itoa(int(v)) }

func mustSlice(t *testing.T, els ...ir.Element) *elements.Slice {
	t.Helper()
	val, err := elements.NewSlice(ir.IntSliceType(), els)
	if err != nil {
		t.Fatal(err)
	}
	return val
}

func TestSliceValue(t *testing.T) {
	v1, v2 := testInt(1), testInt(2)
	slice := mustSlice(t, v1, mustSlice(t, v2))
	if got, want := slice.DefineString(nil), "[]int{1, {2}}"; got != want {
		t.Errorf("slice.DefineString(nil) = %q, want %q", got, want)
	}
	if err := elements.Finalize(slice); err != nil {
		t.Errorf("elements.Finalize(slice) returned an error: %v", err)
	}
}

func TestSliceString(t *testing.T) {
	v1, v2, v3 := testInt(1), testInt(2), testInt(3)
	v4, v5, v6 := testInt(4), testInt(5), testInt(6)

	slice1DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.Int32Type()), Rank: 1}
	slice2DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.Int32Type()), Rank: 2}

	s1D, err := elements.NewSlice(slice1DType, []ir.Element{v1, v2, v3})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s1D.String(), "[]int32{1, 2, 3}"; got != want {
		t.Errorf("s1D.String() = %q, want %q", got, want)
	}

	sEmpty, err := elements.NewSlice(slice1DType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sEmpty.String(), "[]int32{}"; got != want {
		t.Errorf("sEmpty.String() = %q, want %q", got, want)
	}

	sub1, err := elements.NewSlice(slice1DType, []ir.Element{v1, v2, v3})
	if err != nil {
		t.Fatal(err)
	}
	sub2, err := elements.NewSlice(slice1DType, []ir.Element{v4})
	if err != nil {
		t.Fatal(err)
	}
	sub3, err := elements.NewSlice(slice1DType, []ir.Element{v5, v6})
	if err != nil {
		t.Fatal(err)
	}
	s2D, err := elements.NewSlice(slice2DType, []ir.Element{sub1, sub2, sub3})
	if err != nil {
		t.Fatal(err)
	}
	want2D := "[][]int32{\n\t{1, 2, 3},\n\t{4},\n\t{5, 6},\n}"
	if got := s2D.String(); got != want2D {
		t.Errorf("s2D.String() =\n%s\nwant:\n%s", got, want2D)
	}

	str1, err := elements.NewString("Hello", ir.StringType())
	if err != nil {
		t.Fatal(err)
	}
	str2, err := elements.NewString("world", ir.StringType())
	if err != nil {
		t.Fatal(err)
	}
	sliceStrType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.StringType()), Rank: 1}
	sStr, err := elements.NewSlice(sliceStrType, []ir.Element{str1, str2})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sStr.String(), `[]string{"Hello", "world"}`; got != want {
		t.Errorf("sStr.String() = %q, want %q", got, want)
	}
}

func TestSliceConcreteType(t *testing.T) {
	origType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.UnknownType()), Rank: 1}
	wantType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.Int32Type()), Rank: 1}
	s, err := elements.NewSlice(origType, []ir.Element{testInt(1), testInt(2), testInt(3)})
	if err != nil {
		t.Fatal(err)
	}
	sliced, err := s.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{}}, wantType)
	if err != nil {
		t.Fatalf("s.Slice() returned an error: %v", err)
	}
	if sliced.Type() != wantType {
		t.Errorf("sliced.Type() = %v, want %v", sliced.Type(), wantType)
	}
	if s.Type() != origType {
		t.Errorf("s.Type() was mutated to %v, want %v", s.Type(), origType)
	}
}

func TestSliceEmptyAxes(t *testing.T) {
	s := mustSlice(t, testInt(1), testInt(2))
	if _, err := s.Slice(nil, &ir.SliceExpr{}, nil, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), "no axes") {
		t.Errorf("Slice(nil axes) error = %v, want no axes", err)
	}
}

func TestSliceBounds(t *testing.T) {
	nonEmpty := mustSlice(t, testInt(1), testInt(2), testInt(3))
	empty := mustSlice(t)
	cases := []struct {
		name    string
		slice   *elements.Slice
		low     engine.NumericalElement
		high    engine.NumericalElement
		wantStr string
		wantErr string
	}{
		{
			name:    "low_equal_len_non_empty",
			slice:   nonEmpty,
			low:     intConstEl(t, 3),
			wantStr: "[]int{}",
		},
		{
			name:    "low_and_high_equal_len_non_empty",
			slice:   nonEmpty,
			low:     intConstEl(t, 3),
			high:    intConstEl(t, 3),
			wantStr: "[]int{}",
		},
		{
			name:    "low_equal_len_empty",
			slice:   empty,
			low:     intConstEl(t, 0),
			wantStr: "[]int{}",
		},
		{
			name:    "low_and_high_zero_empty",
			slice:   empty,
			low:     intConstEl(t, 0),
			high:    intConstEl(t, 0),
			wantStr: "[]int{}",
		},
		{
			name:    "valid_subslice",
			slice:   nonEmpty,
			low:     intConstEl(t, 1),
			high:    intConstEl(t, 3),
			wantStr: "[]int{2, 3}",
		},
		{
			name:    "negative_low",
			slice:   nonEmpty,
			low:     intConstEl(t, -1),
			wantErr: "lower slice bound out of range [-1:3]",
		},
		{
			name:    "oob_low",
			slice:   nonEmpty,
			low:     intConstEl(t, 4),
			wantErr: "lower slice bound out of range [4:3]",
		},
		{
			name:    "oob_low_empty",
			slice:   empty,
			low:     intConstEl(t, 1),
			wantErr: "lower slice bound out of range [1:0]",
		},
		{
			name:    "negative_high",
			slice:   nonEmpty,
			high:    intConstEl(t, -1),
			wantErr: "higher slice bound out of range [:-1] with 3 elements",
		},
		{
			name:    "oob_high",
			slice:   nonEmpty,
			high:    intConstEl(t, 4),
			wantErr: "higher slice bound out of range [:4] with 3 elements",
		},
		{
			name:    "low_greater_than_high",
			slice:   nonEmpty,
			low:     intConstEl(t, 2),
			high:    intConstEl(t, 1),
			wantErr: "invalid slice bounds: 2 > 1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.slice.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{Low: tc.low, High: tc.high}}, ir.IntSliceType())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Slice() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Slice() unexpected error: %v", err)
			}
			gotSlice, ok := got.(*elements.Slice)
			if !ok {
				t.Fatalf("Slice() returned %T, want *elements.Slice", got)
			}
			if gotStr := gotSlice.DefineString(nil); gotStr != tc.wantStr {
				t.Errorf("Slice() = %q, want %q", gotStr, tc.wantStr)
			}
		})
	}
}

func TestSliceStride(t *testing.T) {
	s := mustSlice(t, testInt(1), testInt(2), testInt(3), testInt(4), testInt(5))
	empty := mustSlice(t)
	file := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("slicetest")}}
	mySliceType := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("MySlice")},
		FFile:      file,
		Underlying: ir.TypeExpr(nil, ir.IntSliceType()),
	}
	cases := []struct {
		name              string
		slice             *elements.Slice
		low, high, stride engine.NumericalElement
		typ               ir.Type
		wantStr           string
		wantErr           string
	}{
		{name: "s[1:4:2]", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 4), stride: intConstEl(t, 2), wantStr: "[]int{2, 4}"},
		{name: "s[::2]", slice: s, stride: intConstEl(t, 2), wantStr: "[]int{1, 3, 5}"},
		{name: "s[1::2]", slice: s, low: intConstEl(t, 1), stride: intConstEl(t, 2), wantStr: "[]int{2, 4}"},
		{name: "s[:3:2]", slice: s, high: intConstEl(t, 3), stride: intConstEl(t, 2), wantStr: "[]int{1, 3}"},
		{name: "s[1:3:]", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 3), wantStr: "[]int{2, 3}"},
		{name: "s[::]", slice: s, wantStr: "[]int{1, 2, 3, 4, 5}"},
		{name: "s[1:4:1]", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 4), stride: intConstEl(t, 1), wantStr: "[]int{2, 3, 4}"},
		{name: "s[3:3:2]", slice: s, low: intConstEl(t, 3), high: intConstEl(t, 3), stride: intConstEl(t, 2), wantStr: "[]int{}"},
		{name: "s[len(s)::2]", slice: s, low: intConstEl(t, 5), stride: intConstEl(t, 2), wantStr: "[]int{}"},
		{name: "empty[::2]", slice: empty, stride: intConstEl(t, 2), wantStr: "[]int{}"},
		{name: "large_stride", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 4), stride: intConstEl(t, 100), wantStr: "[]int{2}"},
		{name: "max_int_stride", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 4), stride: intConstEl(t, math.MaxInt), wantStr: "[]int{2}"},
		{name: "named_type_stride", slice: s, low: intConstEl(t, 1), high: intConstEl(t, 5), stride: intConstEl(t, 2), typ: mySliceType, wantStr: "MySlice([]int{2, 4})"},
		{name: "zero_stride", slice: s, stride: intConstEl(t, 0), wantErr: "slice stride 0 must be positive"},
		{name: "negative_stride", slice: s, stride: intConstEl(t, -2), wantErr: "slice stride -2 must be positive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			typ := tc.typ
			if typ == nil {
				typ = ir.IntSliceType()
			}
			got, err := tc.slice.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{Low: tc.low, High: tc.high, Stride: tc.stride}}, typ)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Slice() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Slice() unexpected error: %v", err)
			}
			if got.Type() != typ {
				t.Errorf("Slice().Type() = %v, want %v", got.Type(), typ)
			}
			if gotStr := ir.DefineString(file, got); gotStr != tc.wantStr {
				t.Errorf("Slice() = %q, want %q", gotStr, tc.wantStr)
			}
		})
	}
}

func TestSliceNamedAndVarArgsType(t *testing.T) {
	file := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("slicetest")}}
	sliceType := ir.IntSliceType()
	mySliceType := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("MySlice")},
		FFile:      file,
		Underlying: ir.TypeExpr(nil, sliceType),
	}
	outerSliceType := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("OuterSlice")},
		FFile:      file,
		Underlying: ir.TypeExpr(nil, mySliceType),
	}
	varArgsType := &ir.VarArgsType{
		Typ: sliceType,
	}
	src := mustSlice(t, testInt(1), testInt(2), testInt(3))

	t.Run("single_named_type", func(t *testing.T) {
		got, err := src.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{Low: intConstEl(t, 1)}}, mySliceType)
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		named, ok := got.(*elements.NamedType)
		if !ok {
			t.Fatalf("Slice() returned %T, want *elements.NamedType", got)
		}
		if named.Type() != mySliceType {
			t.Errorf("named.Type() = %v, want %v", named.Type(), mySliceType)
		}
		under, ok := named.Underlying().(*elements.Slice)
		if !ok {
			t.Fatalf("named.Underlying() returned %T, want *elements.Slice", named.Underlying())
		}
		if under.Type() != sliceType {
			t.Errorf("under.Type() = %v, want %v", under.Type(), sliceType)
		}
		if gotStr, wantStr := under.DefineString(nil), "[]int{2, 3}"; gotStr != wantStr {
			t.Errorf("under.DefineString(nil) = %q, want %q", gotStr, wantStr)
		}
		if gotStr, wantStr := named.SourceString(file), "MySlice([]int{2, 3})"; gotStr != wantStr {
			t.Errorf("named.SourceString(file) = %q, want %q", gotStr, wantStr)
		}
	})

	t.Run("nested_named_type", func(t *testing.T) {
		got, err := src.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{Low: intConstEl(t, 1), High: intConstEl(t, 2)}}, outerSliceType)
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		outer, ok := got.(*elements.NamedType)
		if !ok {
			t.Fatalf("Slice() returned %T, want *elements.NamedType", got)
		}
		if outer.Type() != outerSliceType {
			t.Errorf("outer.Type() = %v, want %v", outer.Type(), outerSliceType)
		}
		inner, ok := outer.Underlying().(*elements.NamedType)
		if !ok {
			t.Fatalf("outer.Underlying() returned %T, want *elements.NamedType", outer.Underlying())
		}
		if inner.Type() != mySliceType {
			t.Errorf("inner.Type() = %v, want %v", inner.Type(), mySliceType)
		}
		under, ok := inner.Underlying().(*elements.Slice)
		if !ok {
			t.Fatalf("inner.Underlying() returned %T, want *elements.Slice", inner.Underlying())
		}
		if under.Type() != sliceType {
			t.Errorf("under.Type() = %v, want %v", under.Type(), sliceType)
		}
		if gotStr, wantStr := under.DefineString(nil), "[]int{2}"; gotStr != wantStr {
			t.Errorf("under.DefineString(nil) = %q, want %q", gotStr, wantStr)
		}
	})

	t.Run("varargs_type", func(t *testing.T) {
		got, err := src.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{{Low: intConstEl(t, 1)}}, varArgsType)
		if err != nil {
			t.Fatalf("Slice() unexpected error: %v", err)
		}
		gotSlice, ok := got.(*elements.Slice)
		if !ok {
			t.Fatalf("Slice() returned %T, want *elements.Slice", got)
		}
		if gotSlice.Type() != sliceType {
			t.Errorf("gotSlice.Type() = %v, want %v", gotSlice.Type(), sliceType)
		}
		if gotStr, wantStr := gotSlice.DefineString(nil), "[]int{2, 3}"; gotStr != wantStr {
			t.Errorf("gotSlice.DefineString(nil) = %q, want %q", gotStr, wantStr)
		}
	})

	t.Run("partial_named_type_nil_underlying", func(t *testing.T) {
		partialType := &ir.NamedType{
			Src:   &ast.TypeSpec{Name: irhelper.IdentAST("PartialSlice")},
			FFile: file,
		}
		got := elements.WrapNamedType(partialType, src)
		named, ok := got.(*elements.NamedType)
		if !ok {
			t.Fatalf("WrapNamedType() returned %T, want *elements.NamedType", got)
		}
		if named.Type() != partialType {
			t.Errorf("named.Type() = %v, want %v", named.Type(), partialType)
		}
		if named.Underlying() != src {
			t.Errorf("named.Underlying() = %v, want %v", named.Underlying(), src)
		}
	})
}

func mustTypedSlice(t *testing.T, typ ir.Type, items ...ir.Element) *elements.Slice {
	t.Helper()
	val, err := elements.NewSlice(typ, items)
	if err != nil {
		t.Fatal(err)
	}
	return val
}

func TestSliceMultiAxis(t *testing.T) {
	bound := func(value int) engine.NumericalElement { return intConstEl(t, value) }
	row := func(values ...int32) *elements.Slice {
		items := make([]ir.Element, len(values))
		for i, value := range values {
			items[i] = testInt(value)
		}
		return mustSlice(t, items...)
	}

	file := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("slicetest")}}
	slice2DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntType()), Rank: 2}
	slice3DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntType()), Rank: 3}
	rowType := &ir.NamedType{Src: &ast.TypeSpec{Name: irhelper.IdentAST("Row")}, FFile: file, Underlying: ir.TypeExpr(nil, ir.IntSliceType())}
	outerRowType := &ir.NamedType{Src: &ast.TypeSpec{Name: irhelper.IdentAST("OuterRow")}, FFile: file, Underlying: ir.TypeExpr(nil, rowType)}
	named2DType := &ir.NamedType{Src: &ast.TypeSpec{Name: irhelper.IdentAST("Named2D")}, FFile: file, Underlying: ir.TypeExpr(nil, slice2DType)}
	outerRowSliceType := &ir.SliceType{DType: ir.TypeExpr(nil, outerRowType), Rank: 1}
	gridType := &ir.NamedType{Src: &ast.TypeSpec{Name: irhelper.IdentAST("Grid")}, FFile: file, Underlying: ir.TypeExpr(nil, outerRowSliceType)}
	varArgs2DType := &ir.VarArgsType{Typ: &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntSliceType()), Rank: 1}}

	ragged2D := mustTypedSlice(t, slice2DType, row(1), row(10, 20, 30, 40), row(2))
	raggedLowEqual := mustTypedSlice(t, slice2DType, row(1, 2), row(10, 20, 30))
	grid2D := mustTypedSlice(t, slice2DType, row(1, 2, 3, 4), row(5, 6, 7, 8), row(9, 10, 11, 12), row(13, 14, 15, 16))
	cube3D := mustTypedSlice(t, slice3DType,
		mustTypedSlice(t, slice2DType, row(1, 2, 3), row(4, 5, 6), row(7, 8, 9)),
		mustTypedSlice(t, slice2DType, row(10, 11, 12)),
		mustTypedSlice(t, slice2DType, row(20, 21, 22), row(23, 24, 25), row(26, 27, 28)),
	)
	wrapOuterRow := func(values ...int32) ir.Element {
		return elements.NewNamedType(outerRowType, elements.NewNamedType(rowType, row(values...)))
	}
	namedInner := mustTypedSlice(t, outerRowSliceType, wrapOuterRow(1, 2, 3), wrapOuterRow(4, 5, 6))

	cases := []struct {
		name       string
		slice      *elements.Slice
		axes       []engine.SliceAxis
		typ        ir.Type
		wantType   ir.Type
		wantString string
		wantErr    string
	}{
		{
			name:       "ragged_skipped_short_rows",
			slice:      ragged2D,
			axes:       []engine.SliceAxis{{Low: bound(1), High: bound(2)}, {Low: bound(2), High: bound(4)}},
			wantString: "[][]int{\n\t{30, 40},\n}",
		},
		{
			name:       "ragged_empty_outer_selection",
			slice:      ragged2D,
			axes:       []engine.SliceAxis{{Low: bound(1), High: bound(1)}, {Low: bound(0), High: bound(5)}},
			wantString: "[][]int{}",
		},
		{
			name:       "ragged_low_equal_rowlen",
			slice:      raggedLowEqual,
			axes:       []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Low: bound(2)}},
			wantString: "[][]int{\n\t{},\n\t{30},\n}",
		},
		{
			name:       "ragged_low_and_high_equal_rowlen",
			slice:      raggedLowEqual,
			axes:       []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Low: bound(2), High: bound(2)}},
			wantString: "[][]int{\n\t{},\n\t{},\n}",
		},
		{
			name:       "strided_2d",
			slice:      grid2D,
			axes:       []engine.SliceAxis{{Stride: bound(2)}, {Low: bound(1), High: bound(4), Stride: bound(2)}},
			wantString: "[][]int{\n\t{2, 4},\n\t{10, 12},\n}",
		},
		{
			name:       "strided_3d",
			slice:      cube3D,
			typ:        slice3DType,
			axes:       []engine.SliceAxis{{Stride: bound(2)}, {Low: bound(0), High: bound(3), Stride: bound(2)}, {Low: bound(1), Stride: bound(2)}},
			wantString: "[][][]int{\n\t{\n\t\t{2},\n\t\t{8},\n\t},\n\t{\n\t\t{21},\n\t\t{27},\n\t},\n}",
		},
		{
			name:       "named_outer_2d",
			slice:      ragged2D,
			typ:        named2DType,
			axes:       []engine.SliceAxis{{Low: bound(1), High: bound(2)}, {Low: bound(1), High: bound(3)}},
			wantString: "Named2D([][]int{\n\t{20, 30},\n})",
		},
		{
			name:       "named_inner_2d",
			slice:      namedInner,
			typ:        outerRowSliceType,
			axes:       []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Low: bound(1), High: bound(3)}},
			wantString: "[]OuterRow{\n\tOuterRow(Row([]int{2, 3})),\n\tOuterRow(Row([]int{5, 6})),\n}",
		},
		{
			name:       "named_nested_outer_and_inner",
			slice:      namedInner,
			typ:        gridType,
			axes:       []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Stride: bound(2)}},
			wantString: "Grid([]OuterRow{\n\tOuterRow(Row([]int{1, 3})),\n\tOuterRow(Row([]int{4, 6})),\n})",
		},
		{
			name:       "varargs_2d",
			slice:      grid2D,
			typ:        varArgs2DType,
			wantType:   varArgs2DType.Typ,
			axes:       []engine.SliceAxis{{Low: bound(1), High: bound(3)}, {Low: bound(1), High: bound(3)}},
			wantString: "[][]int{\n\t{6, 7},\n\t{10, 11},\n}",
		},
		{
			name:    "per_row_high_oob",
			slice:   mustTypedSlice(t, slice2DType, row(1, 2, 3), row(4)),
			axes:    []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Low: bound(1), High: bound(3)}},
			wantErr: "higher slice bound out of range [:3] with 1 elements",
		},
		{
			name:    "per_row_low_oob",
			slice:   mustTypedSlice(t, slice2DType, row(1, 2, 3), row(4)),
			axes:    []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Low: bound(2)}},
			wantErr: "lower slice bound out of range [2:1]",
		},
		{
			name:    "per_row_invalid_stride_zero",
			slice:   raggedLowEqual,
			axes:    []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Stride: bound(0)}},
			wantErr: "slice stride 0 must be positive",
		},
		{
			name:    "per_row_invalid_stride_negative",
			slice:   raggedLowEqual,
			axes:    []engine.SliceAxis{{Low: bound(0), High: bound(2)}, {Stride: bound(-2)}},
			wantErr: "slice stride -2 must be positive",
		},
		{
			name:    "non_slice_type_multi_axis",
			slice:   raggedLowEqual,
			typ:     ir.IntType(),
			axes:    []engine.SliceAxis{{}, {}},
			wantErr: "cannot slice *ir.intType across multiple axes",
		},
		{
			name:    "rank_zero_slice_type_multi_axis",
			slice:   raggedLowEqual,
			typ:     &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntType()), Rank: 0},
			axes:    []engine.SliceAxis{{}, {}},
			wantErr: "cannot get element type",
		},
		{
			name:    "non_slicer_element_multi_axis",
			slice:   row(1, 2),
			typ:     ir.IntSliceType(),
			axes:    []engine.SliceAxis{{}, {}},
			wantErr: "slice expression not supported",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			typ := tc.typ
			if typ == nil {
				typ = slice2DType
			}
			got, err := tc.slice.Slice(nil, &ir.SliceExpr{}, tc.axes, typ)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Slice() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Slice() unexpected error: %v", err)
			}
			wantType := tc.wantType
			if wantType == nil {
				wantType = typ
			}
			if got.Type() != wantType {
				t.Errorf("Slice().Type() = %v, want %v", got.Type(), wantType)
			}
			if gotString := ir.DefineString(file, got); gotString != tc.wantString {
				t.Errorf("Slice() =\n%s\nwant:\n%s", gotString, tc.wantString)
			}
		})
	}

	t.Run("non_mutation_of_original_slices", func(t *testing.T) {
		originalRow0 := row(1, 2, 3)
		originalRow1 := row(4, 5, 6)
		original := mustTypedSlice(t, slice2DType, originalRow0, originalRow1)
		originalString := original.DefineString(nil)

		for _, stride := range []int{1, 2} {
			got, err := original.Slice(nil, &ir.SliceExpr{}, []engine.SliceAxis{
				{Low: bound(0), High: bound(2), Stride: bound(stride)},
				{Low: bound(0), High: bound(2), Stride: bound(stride)},
			}, slice2DType)
			if err != nil {
				t.Fatalf("Slice(stride=%d) unexpected error: %v", stride, err)
			}
			gotSlice := got.(*elements.Slice)
			if err := gotSlice.Elements()[0].(*elements.Slice).SetAt(bound(0), testInt(99)); err != nil {
				t.Fatalf("SetAt() inner unexpected error: %v", err)
			}
			if err := gotSlice.SetAt(bound(0), row(77)); err != nil {
				t.Fatalf("SetAt() outer unexpected error: %v", err)
			}
		}
		if gotOriginal := original.DefineString(nil); gotOriginal != originalString {
			t.Errorf("original outer slice mutated:\ngot:\n%s\nwant:\n%s", gotOriginal, originalString)
		}
		if gotRow0, wantRow0 := originalRow0.DefineString(nil), "[]int{1, 2, 3}"; gotRow0 != wantRow0 {
			t.Errorf("original inner row0 mutated: got %q, want %q", gotRow0, wantRow0)
		}
	})
}

type spySlicer struct {
	gotEnv  *engine.Env
	gotExpr *ir.SliceExpr
	gotAxes []engine.SliceAxis
	gotType ir.Type
}

var _ engine.Slicer = (*spySlicer)(nil)

func (*spySlicer) Type() ir.Type { return ir.IntSliceType() }

func (*spySlicer) SliceAt(*engine.Env, *ir.IndexExpr, engine.NumericalElement, ir.Type) (ir.Element, error) {
	return nil, errors.New("unexpected SliceAt")
}

func (s *spySlicer) Slice(env *engine.Env, expr *ir.SliceExpr, axes []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	s.gotEnv = env
	s.gotExpr = expr
	s.gotAxes = axes
	s.gotType = typ
	return elements.NewSlice(ir.IntSliceType(), []ir.Element{testInt(42)})
}

func TestSliceMultiAxisSubExpr(t *testing.T) {
	slice2DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntType()), Rank: 2}
	axis0 := ir.SliceAxis{Low: irhelper.IntNumberAs(0, ir.Int64Type())}
	axis1 := ir.SliceAxis{Low: irhelper.IntNumberAs(1, ir.Int64Type()), High: irhelper.IntNumberAs(2, ir.Int64Type())}
	engineAxes := []engine.SliceAxis{{Low: intConstEl(t, 0)}, {Low: intConstEl(t, 1)}}

	cases := []struct {
		name        string
		expr        *ir.SliceExpr
		wantNilExpr bool
		wantSubAxes []ir.SliceAxis
	}{
		{
			name:        "shifts_axes_and_updates_type",
			expr:        &ir.SliceExpr{X: irhelper.IntNumberAs(0, ir.IntType()), Axes: []ir.SliceAxis{axis0, axis1}, Typ: slice2DType},
			wantSubAxes: []ir.SliceAxis{axis1},
		},
		{
			name:        "single_axis_expr_clears_sub_axes",
			expr:        &ir.SliceExpr{Axes: []ir.SliceAxis{axis0}, Typ: slice2DType},
			wantSubAxes: nil,
		},
		{
			name:        "nil_expr_stays_nil",
			expr:        nil,
			wantNilExpr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spySlicer{}
			outer := mustTypedSlice(t, slice2DType, spy)
			env := &engine.Env{}
			if _, err := outer.Slice(env, tc.expr, engineAxes, slice2DType); err != nil {
				t.Fatalf("Slice() unexpected error: %v", err)
			}
			if spy.gotEnv != env {
				t.Errorf("sub-slice env = %p, want %p", spy.gotEnv, env)
			}
			if len(spy.gotAxes) != 1 || spy.gotAxes[0] != engineAxes[1] {
				t.Errorf("sub-slice axes = %v, want %v", spy.gotAxes, engineAxes[1:])
			}
			if gotType, wantType := spy.gotType.ReferString(nil), "[]int"; gotType != wantType {
				t.Errorf("sub-slice typ = %q, want %q", gotType, wantType)
			}
			if tc.wantNilExpr {
				if spy.gotExpr != nil {
					t.Errorf("sub-slice expr = %v, want nil", spy.gotExpr)
				}
				return
			}
			if spy.gotExpr == nil || spy.gotExpr == tc.expr {
				t.Fatalf("sub-slice expr = %p, want distinct non-nil copy of %p", spy.gotExpr, tc.expr)
			}
			if !slices.Equal(spy.gotExpr.Axes, tc.wantSubAxes) {
				t.Errorf("sub-slice expr.Axes = %v, want %v", spy.gotExpr.Axes, tc.wantSubAxes)
			}
			if gotExprType := spy.gotExpr.Typ.ReferString(nil); gotExprType != "[]int" {
				t.Errorf("sub-slice expr.Typ = %q, want %q", gotExprType, "[]int")
			}
			if tc.expr.Typ != slice2DType {
				t.Errorf("original expr.Typ mutated to %v, want %v", tc.expr.Typ, slice2DType)
			}
		})
	}
}

type failingUnderElement struct {
	err error
}

func (failingUnderElement) Type() ir.Type                { return ir.IntType() }
func (f failingUnderElement) Under() (ir.Element, error) { return nil, f.err }

func TestSliceElement(t *testing.T) {
	file := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("slicetest")}}
	namedType := &ir.NamedType{Src: &ast.TypeSpec{Name: irhelper.IdentAST("MySlice")}, FFile: file, Underlying: ir.TypeExpr(nil, ir.IntSliceType())}
	wrapped := elements.NewNamedType(namedType, mustSlice(t, testInt(1), testInt(2), testInt(3)))

	got, err := elements.SliceElement(nil, nil, wrapped, []engine.SliceAxis{{Low: intConstEl(t, 1)}}, namedType)
	if err != nil {
		t.Fatalf("SliceElement(named) unexpected error: %v", err)
	}
	if gotStr, wantStr := ir.DefineString(file, got), "MySlice([]int{2, 3})"; gotStr != wantStr {
		t.Errorf("SliceElement(named) = %q, want %q", gotStr, wantStr)
	}

	cases := []struct {
		name    string
		expr    *ir.SliceExpr
		el      ir.Element
		wantSub string
	}{
		{name: "nil_expr", el: testInt(1), wantSub: "slice expression not supported for <nil> expression (element: elements_test.testInt)"},
		{name: "empty_expr", expr: &ir.SliceExpr{}, el: testInt(1), wantSub: "slice expression not supported for <nil> expression"},
		{name: "expr_with_x", expr: &ir.SliceExpr{X: irhelper.IntNumberAs(1, ir.IntType())}, el: testInt(1), wantSub: "slice expression not supported for 1 expression"},
		{name: "nil_element", el: nil, wantSub: "slice expression not supported for <nil> expression (element: <nil>)"},
		{name: "under_error", el: failingUnderElement{err: errors.New("unwrap failed")}, wantSub: "unwrap failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := elements.SliceElement(nil, tc.expr, tc.el, []engine.SliceAxis{{}}, ir.IntSliceType()); err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("SliceElement() error = %v, want substring %q", err, tc.wantSub)
			}
		})
	}
}

type fakeUnknownShaper struct {
	sh  shapes.Shape
	err error
}

func (fakeUnknownShaper) Type() ir.Type                      { return ir.UnknownType() }
func (f fakeUnknownShaper) EvalShape() (shapes.Shape, error) { return f.sh, f.err }

type fakeUnknownNoShaper struct{}

func (fakeUnknownNoShaper) Type() ir.Type { return ir.UnknownType() }

func TestSliceLengthUnknownShape(t *testing.T) {
	anySlice := &ir.SliceType{DType: ir.TypeExpr(nil, ir.AnyType()), Rank: 1}
	dynShape := shapes.Shape{DType: dtypes.Int32, Dimensions: []int{shapes.DynamicDim}}
	evalErr := errors.New("eval shape failed")
	cases := []struct {
		name      string
		sliceType ir.Type
		elts      []ir.Element
		want      int
		wantUndef bool
		wantErr   string
	}{
		{name: "scalar_tf_shape_zero_axes", elts: []ir.Element{fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 0)}}, want: 0},
		{name: "known_rank_tf_shape", elts: []ir.Element{fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 2)}}, want: 2},
		{name: "prefix_plus_known_rank_tf_shape", elts: []ir.Element{testInt(2), fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 2)}}, want: 3},
		{name: "scalar_unknown_element", elts: []ir.Element{fakeUnknownShaper{sh: shapes.Make(dtypes.Int32)}}, want: 1},
		{name: "interface_slice_keeps_1d_element_as_one", sliceType: anySlice, elts: []ir.Element{fakeUnknownShaper{sh: shapes.Make(dtypes.Float32, 3)}}, want: 1},
		{name: "dynamic_rank_undef", elts: []ir.Element{fakeUnknownShaper{sh: dynShape}}, wantUndef: true},
		{name: "invalid_shape_undef", elts: []ir.Element{elements.Unknown()}, wantUndef: true},
		{name: "missing_eval_shaper_undef", elts: []ir.Element{fakeUnknownNoShaper{}}, wantUndef: true},
		{name: "eval_shape_error_propagated", elts: []ir.Element{fakeUnknownShaper{err: evalErr}}, wantErr: "eval shape failed"},
		{name: "non_1d_shape_error", elts: []ir.Element{fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 2, 3)}}, wantErr: "cannot determine length"},
	}
	var _ engine.EvalShaper = fakeUnknownShaper{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sliceType := tc.sliceType
			if sliceType == nil {
				sliceType = ir.IntSliceType()
			}
			s, err := elements.NewSlice(sliceType, tc.elts)
			if err != nil {
				t.Fatalf("NewSlice() failed: %v", err)
			}
			got, err := s.Length(nil)
			if tc.wantUndef {
				if !undef.Is(err) {
					t.Fatalf("Length() = (%d, %v), want undef error", got, err)
				}
				return
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Length() = (%d, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Length() failed: %v", err)
			}
			if got != tc.want {
				t.Errorf("Length() = %d, want %d", got, tc.want)
			}
		})
	}
}

type testConstElement struct {
	engine.NumericalElement
	cst engine.Constant
}

func (c testConstElement) Type() ir.Type             { return c.cst.Type() }
func (c testConstElement) Constant() engine.Constant { return c.cst }

func intConstEl(t *testing.T, v int) engine.ConstantElement {
	t.Helper()
	cst, err := numbers.NewConstant(ir.IntType(), v)
	if err != nil {
		t.Fatalf("numbers.NewConstant(%d): %v", v, err)
	}
	return testConstElement{cst: cst}
}

func TestAxesFromElement(t *testing.T) {
	c2, c3 := intConstEl(t, 2), intConstEl(t, 3)

	cases := []struct {
		name      string
		el        ir.Element
		want      []int
		wantUndef bool
		wantErr   string
	}{
		{name: "concrete", el: mustSlice(t, c2, c3), want: []int{2, 3}},
		{name: "empty_scalar", el: mustSlice(t), want: []int{}},
		{name: "nil", el: nil, wantUndef: true},
		{name: "unknown", el: elements.Unknown(), wantUndef: true},
		{name: "contains_unknown", el: mustSlice(t, c2, elements.Unknown()), wantUndef: true},
		{name: "unpacked_rank_mismatch", el: mustSlice(t, fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 2)}), wantUndef: true},
		{name: "non_constant_int", el: mustSlice(t, c2, testInt(3)), wantUndef: true},
		{name: "non_1d_unknown_shaper_error", el: mustSlice(t, fakeUnknownShaper{sh: shapes.Make(dtypes.Int32, 2, 3)}), wantErr: "cannot determine length"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := elements.AxesFromElement(tc.el)
			if tc.wantUndef {
				if !undef.Is(err) {
					t.Fatalf("AxesFromElement() = (%v, %v), want undef", got, err)
				}
				return
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("AxesFromElement() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("AxesFromElement() unexpected error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("AxesFromElement() = %v, want %v", got, tc.want)
			}
		})
	}
}
