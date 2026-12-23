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
		low     engine.NumericalElement
		high    engine.NumericalElement
		stride  engine.NumericalElement
		wantSrc string
	}{
		{
			name:    "omitted_bounds",
			wantSrc: "x[:]",
		},
		{
			name:    "low_bound_only",
			expr:    &ir.SliceExpr{},
			low:     newStubElement("1"),
			wantSrc: "x[1:]",
		},
		{
			name:    "high_bound_only",
			high:    newStubElement("3"),
			wantSrc: "x[:3]",
		},
		{
			name:    "both_bounds",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{}},
			low:     newStubElement("1"),
			high:    newStubElement("3"),
			wantSrc: "x[1:3]",
		},
		{
			name:    "stride_only",
			expr:    &ir.SliceExpr{},
			stride:  newStubElement("2"),
			wantSrc: "x[::2]",
		},
		{
			name:    "bounds_and_stride",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			low:     newStubElement("1"),
			high:    newStubElement("4"),
			stride:  newStubElement("2"),
			wantSrc: "x[1:4:2]",
		},
		{
			name:    "omitted_stride_with_bounds",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			low:     newStubElement("1"),
			high:    newStubElement("3"),
			wantSrc: "x[1:3:]",
		},
		{
			name:    "omitted_bounds_and_stride_slice3",
			expr:    &ir.SliceExpr{Src: &ast.SliceExpr{Slice3: true}},
			wantSrc: "x[::]",
		},
		{
			name:    "axis_ast_slice3",
			expr:    &ir.SliceExpr{Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}}}},
			wantSrc: "x[::]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x := newStubElement("x")
			axes := []engine.SliceAxis{{Low: tc.low, High: tc.high, Stride: tc.stride}}

			got, err := cpevops.NewSlice(nil, tc.expr, x, axes, typ)
			if err != nil {
				t.Fatalf("cpevops.NewSlice(..., axes=%v, ...) unexpected error: %v", axes, err)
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
			if l, ok := tc.low.(*stubElement); ok && l.lastFrom != from {
				t.Errorf("low.SourceString received file %v, want %v", l.lastFrom, from)
			}
			if h, ok := tc.high.(*stubElement); ok && h.lastFrom != from {
				t.Errorf("high.SourceString received file %v, want %v", h.lastFrom, from)
			}
			if s, ok := tc.stride.(*stubElement); ok && s.lastFrom != from {
				t.Errorf("stride.SourceString(%p) received file %p, want %p", from, s.lastFrom, from)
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
