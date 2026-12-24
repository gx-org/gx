package cpevops_test

import (
	"strings"
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cpevops"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type stubElement struct {
	engine.Element
	src      string
	lastFrom *ir.File
}

func newStubElement(src string) *stubElement {
	return &stubElement{
		Element: elements.Unknown(),
		src:     src,
	}
}

func (s *stubElement) SourceString(from *ir.File) string {
	s.lastFrom = from
	return s.src
}

type stubNumericalElement struct {
	engine.NumericalElement
}

func TestNewSlice(t *testing.T) {
	typ := ir.IntSliceType()
	from := &ir.File{}

	tests := []struct {
		name    string
		expr    *ir.SliceExpr
		axes    []engine.SliceAxis
		wantSrc string
	}{
		{
			name:    "omitted_bounds",
			axes:    []engine.SliceAxis{{}},
			wantSrc: "x[:]",
		},
		{
			name:    "low_bound_only",
			expr:    &ir.SliceExpr{},
			axes:    []engine.SliceAxis{{Low: newStubElement("1")}},
			wantSrc: "x[1:]",
		},
		{
			name:    "high_bound_only",
			axes:    []engine.SliceAxis{{High: newStubElement("3")}},
			wantSrc: "x[:3]",
		},
		{
			name:    "both_bounds",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("3")}},
			wantSrc: "x[1:3]",
		},
		{
			name:    "stride_only",
			expr:    &ir.SliceExpr{},
			axes:    []engine.SliceAxis{{Stride: newStubElement("2")}},
			wantSrc: "x[::2]",
		},
		{
			name:    "bounds_and_stride",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("4"), Stride: newStubElement("2")}},
			wantSrc: "x[1:4:2]",
		},
		{
			name:    "omitted_stride_with_bounds",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("3")}},
			wantSrc: "x[1:3:]",
		},
		{
			name:    "omitted_bounds_and_stride_slice3",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			axes:    []engine.SliceAxis{{}},
			wantSrc: "x[::]",
		},
		{
			name:    "axis_ast_slice3",
			expr:    &ir.SliceExpr{Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}}}},
			axes:    []engine.SliceAxis{{}},
			wantSrc: "x[::]",
		},
		{
			name:    "two_axis",
			expr:    &ir.SliceExpr{Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{}}, {Src: &ast.SliceExpr{}}}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("3")}, {Low: newStubElement("2"), High: newStubElement("5")}},
			wantSrc: "x[1:3][2:5]",
		},
		{
			name:    "three_axis_mixed_2_and_3_index",
			expr:    &ir.SliceExpr{Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{}}, {Src: &ast.SliceExpr{Slice3: true}}, {Src: &ast.SliceExpr{}}}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1")}, {Low: newStubElement("0"), High: newStubElement("6"), Stride: newStubElement("2")}, {High: newStubElement("4")}},
			wantSrc: "x[1:][0:6:2][:4]",
		},
		{
			name:    "three_axis_stride_without_ast_src",
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("4"), Stride: newStubElement("2")}, {}, {Stride: newStubElement("3")}},
			wantSrc: "x[1:4:2][:][::3]",
		},
		{
			name:    "inner_axis_omitted_stride_slice3",
			expr:    &ir.SliceExpr{Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{}}, {Src: &ast.SliceExpr{Slice3: true}}, {Src: &ast.SliceExpr{Slice3: true}}}},
			axes:    []engine.SliceAxis{{Low: newStubElement("0"), High: newStubElement("2")}, {Low: newStubElement("1"), High: newStubElement("3")}, {}},
			wantSrc: "x[0:2][1:3:][::]",
		},
		{
			name:    "expr_src_slice3_only_falls_back_to_axis_0",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}, Axes: []ir.SliceAxis{{}, {}}},
			axes:    []engine.SliceAxis{{Low: newStubElement("1"), High: newStubElement("3")}, {Low: newStubElement("2"), High: newStubElement("4")}},
			wantSrc: "x[1:3:][2:4]",
		},
		{
			name:    "expr_src_slice3_with_shorter_expr_axes",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			axes:    []engine.SliceAxis{{}, {Low: newStubElement("2")}},
			wantSrc: "x[::][2:]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x := newStubElement("x")

			got, err := cpevops.NewSlice(nil, tc.expr, x, tc.axes, typ)
			if err != nil {
				t.Fatalf("cpevops.NewSlice(..., axes=%v, ...) unexpected error: %v", tc.axes, err)
			}
			if got.Type() != typ {
				t.Errorf("got.Type() = %v, want %v", got.Type(), typ)
			}
			if gotSrc := got.SourceString(from); gotSrc != tc.wantSrc {
				t.Errorf("got.SourceString(from) = %q, want %q", gotSrc, tc.wantSrc)
			}
			if x.lastFrom != from {
				t.Errorf("x.SourceString received file %v, want %v", x.lastFrom, from)
			}
			for i, ax := range tc.axes {
				if l, ok := ax.Low.(*stubElement); ok && l.lastFrom != from {
					t.Errorf("axes[%d].Low.SourceString received file %p, want %p", i, l.lastFrom, from)
				}
				if h, ok := ax.High.(*stubElement); ok && h.lastFrom != from {
					t.Errorf("axes[%d].High.SourceString received file %p, want %p", i, h.lastFrom, from)
				}
				if s, ok := ax.Stride.(*stubElement); ok && s.lastFrom != from {
					t.Errorf("axes[%d].Stride.SourceString received file %p, want %p", i, s.lastFrom, from)
				}
			}
			if gotSrc := got.SourceString(nil); gotSrc != tc.wantSrc {
				t.Errorf("got.SourceString(nil) = %q, want %q", gotSrc, tc.wantSrc)
			}
		})
	}
}

func TestNewSliceErrors(t *testing.T) {
	x := newStubElement("x")
	typ := ir.IntSliceType()

	tests := []struct {
		name    string
		axes    []engine.SliceAxis
		wantErr string
	}{
		{
			name:    "nil_axes",
			axes:    nil,
			wantErr: "slice expression has no axes",
		},
		{
			name:    "empty_axes",
			axes:    []engine.SliceAxis{},
			wantErr: "slice expression has no axes",
		},
		{
			name:    "non_element_low_bound",
			axes:    []engine.SliceAxis{{Low: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
		{
			name:    "non_element_high_bound",
			axes:    []engine.SliceAxis{{High: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
		{
			name:    "non_element_stride",
			axes:    []engine.SliceAxis{{Stride: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
		{
			name:    "non_element_inner_low_bound",
			axes:    []engine.SliceAxis{{Low: newStubElement("0")}, {Low: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
		{
			name:    "non_element_inner_high_bound",
			axes:    []engine.SliceAxis{{}, {High: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
		{
			name:    "non_element_inner_stride",
			axes:    []engine.SliceAxis{{}, {}, {Stride: stubNumericalElement{}}},
			wantErr: "cannot convert",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cpevops.NewSlice(nil, &ir.SliceExpr{}, x, tc.axes, typ)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("cpevops.NewSlice(..., axes=%v, ...) = (%v, %v), want error containing %q", tc.axes, got, err, tc.wantErr)
			}
			if got != nil {
				t.Errorf("cpevops.NewSlice(..., axes=%v, ...) element = %v, want nil", tc.axes, got)
			}
		})
	}
}
