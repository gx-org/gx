package interp_test

import (
	"math/big"
	"strings"
	"testing"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/grapheval"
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

type symbolicUndefBool struct{}

func (symbolicUndefBool) Type() ir.Type { return ir.BoolType() }

func (symbolicUndefBool) Expr(ir.Evaluator, ast.Expr) ([]ir.Expr, error) {
	return nil, undef.Err()
}

func (symbolicUndefBool) SourceString(*ir.File) string { return "symbolicBool" }

func (symbolicUndefBool) AlgExpr(ir.Evaluator) (cmp.Expr, error) {
	return nil, undef.Err()
}

func TestIfNonConstantConditionError(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

func DynamicCompare(x int32) int32 {
	if x == 5 {
		return 1
	}
	return 2
}

func DynamicBool(cond bool) int32 {
	if cond {
		return 1
	}
	return 2
}
`); err != nil {
		t.Fatalf("pkg.Build() unexpected error: %v", err)
	}

	rtm, err := backend.New(bld)
	if err != nil {
		t.Fatalf("backend.New() unexpected error: %v", err)
	}
	t.Cleanup(rtm.Backend().Finalize)

	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("rtm.Device(0) unexpected error: %v", err)
	}

	intArg, err := hostio.AtomIntegerValue(ir.Int32Type(), int32(5))
	if err != nil {
		t.Fatalf("AtomIntegerValue() unexpected error: %v", err)
	}
	boolArg, err := hostio.AtomBoolValue(ir.BoolType(), true)
	if err != nil {
		t.Fatalf("AtomBoolValue() unexpected error: %v", err)
	}

	tests := []struct {
		name     string
		fn       string
		arg      hostio.Value
		wantLine string
	}{
		{name: "dynamic_comparison", fn: "DynamicCompare", arg: intArg, wantLine: ":4:"},
		{name: "dynamic_bool", fn: "DynamicBool", arg: boolArg, wantLine: ":11:"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fn := pkg.IR().FindFunc(tc.fn).(*ir.FuncDecl)
			_, err := grapheval.TraceAndRun(dev, fn, nil, []hostio.Value{tc.arg}, nil, nil)
			if err == nil {
				t.Fatalf("grapheval.TraceAndRun(%s) succeeded, want error", tc.fn)
			}
			if undef.Is(err) {
				t.Errorf("grapheval.TraceAndRun(%s) returned bare undef.Err(): %v", tc.fn, err)
			}
			got := err.Error()
			if strings.Contains(got, "undefined evaluation") {
				t.Errorf("grapheval.TraceAndRun(%s) error %q unexpectedly mentions undefined evaluation", tc.fn, got)
			}
			if !strings.Contains(got, "expected constant bool") {
				t.Errorf("grapheval.TraceAndRun(%s) error = %q, want substring %q", tc.fn, got, "expected constant bool")
			}
			if !strings.Contains(got, tc.wantLine) {
				t.Errorf("grapheval.TraceAndRun(%s) error = %q, want source line %q", tc.fn, got, tc.wantLine)
			}
		})
	}
}

func TestIfSymbolicConditionInCompevalReturnsUndef(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, `package testpkg

//gx:compeval
func pick(cond bool) int {
	if cond {
		return 2
	}
	return 1
}

func caller(cond bool) int {
	return pick(cond)
}
`)
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	pickFn := pkg.FindFunc("pick").(*ir.FuncDecl)
	callerFn := pkg.FindFunc("caller").(*ir.FuncDecl)
	callExpr := callerFn.Body.List[0].(*ir.ReturnStmt).Results[0].(*ir.FuncCallExpr)

	_, err = fitp.EvalFunc(pickFn, callExpr, []ir.Element{symbolicUndefBool{}})
	if !undef.Is(err) {
		t.Errorf("EvalFunc(pick, symbolicUndefBool) error = %v, want undef.Err()", err)
	}
}
