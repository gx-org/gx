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
