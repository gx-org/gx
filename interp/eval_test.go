package interp_test

import (
	"math/big"
	"strings"
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestEvalSliceExprStride(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, "package testpkg\n")
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	intLit := func(val int64) ir.Expr {
		return &ir.NumberCastExpr{X: &ir.NumberInt{Val: big.NewInt(val)}, Typ: ir.IntType()}
	}
	sliceLit := &ir.SliceLitExpr{
		Typ:  ir.IntSliceType(),
		Elts: []ir.Expr{intLit(1), intLit(2), intLit(3), intLit(4)},
	}
	cases := []struct {
		name    string
		axis    ir.SliceAxis
		wantStr string
		wantErr string
	}{
		{name: "with_stride", axis: ir.SliceAxis{Low: intLit(1), Stride: intLit(2)}, wantStr: "[]int{int(2), int(4)}"},
		{name: "nil_stride", axis: ir.SliceAxis{Low: intLit(1), High: intLit(3)}, wantStr: "[]int{int(2), int(3)}"},
		{name: "zero_stride_error", axis: ir.SliceAxis{Stride: intLit(0)}, wantErr: "slice stride 0 must be positive"},
		{name: "stride_eval_error", axis: ir.SliceAxis{Stride: &ir.Ident{Src: &ast.Ident{Name: "missing"}}}, wantErr: "undefined: missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expr := &ir.SliceExpr{X: sliceLit, Axes: []ir.SliceAxis{tc.axis}, Typ: ir.IntSliceType()}
			got, err := fitp.EvalExpr(expr)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("EvalExpr() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("EvalExpr() unexpected error: %v", err)
			}
			if gotStr := ir.DefineString(nil, got); gotStr != tc.wantStr {
				t.Errorf("EvalExpr() = %q, want %q", gotStr, tc.wantStr)
			}
		})
	}
}
