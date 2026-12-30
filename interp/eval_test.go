package interp_test

import (
	"go/token"
	"math/big"
	"strings"
	"testing"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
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

func TestEvalCastUnboundGenericTypeParam(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, `package testpkg

type floats interface {
	float32 | float64
}

func Identity[T floats](x T) T {
	return x
}
`)
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	fn := pkg.FindFunc("Identity").(*ir.FuncDecl)
	xParam := fn.FType.Params.Fields()[0]
	tParam := xParam.Type().(*ir.GenericTypeParam)
	subFitp, err := fitp.SubInterp(nil, map[string]ir.Element{
		tParam.NameDef().Name: elements.NewGenType(tParam),
	})
	if err != nil {
		t.Fatalf("SubInterp() unexpected error: %v", err)
	}
	oneLit := &ir.NumberCastExpr{
		X:   &ir.NumberInt{Src: &ast.BasicLit{Kind: token.INT, Value: "1"}, Val: big.NewInt(1)},
		Typ: tParam,
	}
	arrayType := ir.NewArrayType(&ast.ArrayType{}, tParam, ir.NewRank([]int{2}))
	atomicArrayType := ir.NewArrayType(nil, tParam, &ir.Rank{})
	xArrType := ir.NewArrayType(&ast.ArrayType{}, ir.Float32Type(), ir.NewRank([]int{1}))
	oneFloatArr := &ir.ArrayLitExpr{
		Src: &ast.CompositeLit{},
		Typ: xArrType,
		Elts: []ir.Expr{
			&ir.NumberCastExpr{X: &ir.NumberInt{Src: &ast.BasicLit{Kind: token.INT, Value: "1"}, Val: big.NewInt(1)}, Typ: ir.Float32Type()},
		},
	}

	cases := []struct {
		name string
		expr ir.Expr
	}{
		{
			name: "cast_number_to_type_param",
			expr: &ir.CastExpr{Src: &ast.CallExpr{}, Typ: tParam, X: oneLit},
		},
		{
			name: "cast_array_to_type_param",
			expr: &ir.CastExpr{Src: &ast.CallExpr{}, Typ: tParam, X: oneFloatArr},
		},
		{
			name: "type_assert_to_type_param",
			expr: &ir.TypeAssertExpr{Src: &ast.TypeAssertExpr{}, Typ: tParam, X: oneFloatArr},
		},
		{
			name: "cast_number_to_generic_array",
			expr: &ir.CastExpr{Src: &ast.CallExpr{}, Typ: arrayType, X: oneLit},
		},
		{
			name: "cast_number_to_atomic_generic_array",
			expr: &ir.CastExpr{Src: &ast.CallExpr{}, Typ: atomicArrayType, X: oneLit},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := subFitp.EvalExpr(tc.expr)
			if !undef.Is(err) {
				t.Fatalf("EvalExpr() = (%v, %v), want undef error", got, err)
			}
		})
	}
}

func TestEvalSliceExprNonSlicer(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, "package testpkg\n")
	file := pkg.File("")
	fitp, err := itp.ForFile(file)
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	tokFile := file.FileSet().AddFile("slice.gx", -1, 16)
	strLit := &ir.StringLiteral{Src: &ast.BasicLit{ValuePos: tokFile.Pos(0), Kind: token.STRING, Value: `"abc"`}}
	cases := []struct {
		name    string
		src     *ast.SliceExpr
		wantPos bool
	}{
		{name: "nil_src", src: nil, wantPos: false},
		{name: "src_nil_x", src: &ast.SliceExpr{X: nil}, wantPos: false},
		{name: "with_src", src: &ast.SliceExpr{X: strLit.Src}, wantPos: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expr := &ir.SliceExpr{Src: tc.src, X: strLit, Axes: []ir.SliceAxis{{}}, Typ: ir.IntSliceType()}
			got, err := fitp.EvalExpr(expr)
			if err == nil {
				t.Fatalf("EvalExpr() = (%v, nil), want error", got)
			}
			for _, sub := range []string{
				"GX internal error",
				`slice expression not supported for "abc" expression`,
				"*elements.String",
			} {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("EvalExpr() error = %q, want substring %q", err.Error(), sub)
				}
			}
			if hasPos := strings.Contains(err.Error(), "slice.gx:1:1:"); hasPos != tc.wantPos {
				t.Errorf("EvalExpr() error position presence = %v, want %v (err=%q)", hasPos, tc.wantPos, err.Error())
			}
		})
	}
}

func TestFuncTypeErrorWithPos(t *testing.T) {
	pkg, itp, env := buildTestInterp(t, `package testpkg

type floats interface {
	float32 | float64
}

func makeLit[T floats]() func(T) T {
	return func(x T) T { return x }
}

func ident(x float32) float32 { return x }

func callFn[T floats](fn func(T) T, x T) T {
	return fn(x)
}
`)
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	identFn := pkg.FindFunc("ident").(*ir.FuncDecl)
	badFitp, err := fitp.SubInterp(nil, map[string]ir.Element{
		"T":  newInt32Element(t, env, 1),
		"fn": elements.NewFunc(identFn, nil),
	})
	if err != nil {
		t.Fatalf("SubInterp() unexpected error: %v", err)
	}

	makeLitDecl := pkg.FindFunc("makeLit").(*ir.FuncDecl)
	retExpr := makeLitDecl.Body.List[0].(*ir.ReturnStmt).Results[0]
	if fv, isFV := retExpr.(*ir.FuncValExpr); isFV {
		retExpr = fv.X()
	}
	lit := retExpr.(*ir.FuncLit)

	callFnDecl := pkg.FindFunc("callFn").(*ir.FuncDecl)
	callExpr := callFnDecl.Body.List[0].(*ir.ReturnStmt).Results[0].(*ir.FuncCallExpr)

	for _, tc := range []struct {
		name     string
		expr     ir.Expr
		wantLine string
	}{
		{name: "func_lit", expr: lit, wantLine: ":8:"},
		{name: "func_call", expr: callExpr, wantLine: ":14:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := badFitp.EvalExpr(tc.expr)
			if err == nil {
				t.Fatalf("EvalExpr() = %v, want error", got)
			}
			for _, sub := range []string{tc.wantLine, "is not a type"} {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("EvalExpr() error = %q, want substring %q", err.Error(), sub)
				}
			}
		})
	}
}

func TestGenericMethodValueBindsReceiverParams(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, `package testpkg

type floats interface {
	float32 | float64
}

type Box[T floats] struct {
	v T
}

func (b Box[T]) Get() T {
	var zero T
	return b.v + zero
}

func CallMethodVal() float32 {
	b := Box[float32]{v: 5}
	fn := b.Get
	return fn()
}

type Vec[N int] struct {
	v [N]float32
}

func (v Vec[N]) AxisLen() int32 {
	a := [N]float32{}
	return int32(len(a))
}

func CallNonTypeMethodVal() int32 {
	v := Vec[2]{v: [2]float32{3, 4}}
	fn := v.AxisLen
	return fn()
}
`)
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	for _, tc := range []struct {
		fn, want string
	}{
		{"CallMethodVal", "float32(5)"},
		{"CallNonTypeMethodVal", "int32(2)"},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			fn := pkg.FindFunc(tc.fn).(*ir.FuncDecl)
			outs, err := fitp.EvalFunc(fn, nil, nil)
			if err != nil || len(outs) != 1 {
				t.Fatalf("EvalFunc(%s) = (%v, %v), want 1 output", tc.fn, outs, err)
			}
			if got := ir.DefineString(nil, outs[0]); got != tc.want {
				t.Errorf("EvalFunc(%s) = %q, want %q", tc.fn, got, tc.want)
			}
		})
	}
}

func TestEvalSliceExprMultiAxis(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, "package testpkg\n")
	fitp, err := itp.ForFile(pkg.File(""))
	if err != nil {
		t.Fatalf("ForFile() unexpected error: %v", err)
	}
	intLiteral := func(val int64) ir.Expr {
		return &ir.NumberCastExpr{X: &ir.NumberInt{Val: big.NewInt(val)}, Typ: ir.IntType()}
	}
	slice1DType := ir.IntSliceType()
	slice2DType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.IntType()), Rank: 2}
	rowLiteral := func(values ...int64) ir.Expr {
		elements := make([]ir.Expr, len(values))
		for i, value := range values {
			elements[i] = intLiteral(value)
		}
		return &ir.SliceLitExpr{Typ: slice1DType, Elts: elements}
	}
	slice2DLiteral := &ir.SliceLitExpr{
		Typ:  slice2DType,
		Elts: []ir.Expr{rowLiteral(1, 2, 3, 4), rowLiteral(5), rowLiteral(6, 7, 8, 9)},
	}
	cases := []struct {
		name       string
		axes       []ir.SliceAxis
		wantString string
		wantErr    string
	}{
		{
			name:       "strided_2d_ragged",
			axes:       []ir.SliceAxis{{Stride: intLiteral(2)}, {Low: intLiteral(1), High: intLiteral(4), Stride: intLiteral(2)}},
			wantString: "[][]int{\n\t{int(2), int(4)},\n\t{int(7), int(9)},\n}",
		},
		{
			name:       "empty_outer_skips_ragged_inner_bounds",
			axes:       []ir.SliceAxis{{Low: intLiteral(2), High: intLiteral(2)}, {Low: intLiteral(0), High: intLiteral(10)}},
			wantString: "[][]int{}",
		},
		{
			name:    "inner_oob_error",
			axes:    []ir.SliceAxis{{Low: intLiteral(0), High: intLiteral(2)}, {Low: intLiteral(1), High: intLiteral(3)}},
			wantErr: "higher slice bound out of range [:3] with 1 elements",
		},
		{
			name:    "inner_zero_stride_error",
			axes:    []ir.SliceAxis{{Low: intLiteral(0), High: intLiteral(2)}, {Stride: intLiteral(0)}},
			wantErr: "slice stride 0 must be positive",
		},
		{
			name:    "inner_stride_eval_error",
			axes:    []ir.SliceAxis{{Low: intLiteral(0), High: intLiteral(1)}, {Stride: &ir.Ident{Src: &ast.Ident{Name: "missing"}}}},
			wantErr: "undefined: missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expr := &ir.SliceExpr{X: slice2DLiteral, Axes: tc.axes, Typ: slice2DType}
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
			if gotString := ir.DefineString(nil, got); gotString != tc.wantString {
				t.Errorf("EvalExpr() =\n%s\nwant:\n%s", gotString, tc.wantString)
			}
		})
	}
}

func TestNamedTypeNumberSingleWrapping(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, `package testpkg

type T int32

const c T = 2

func FromConst() T {
	return c
}

func FromCastLit() T {
	return T(2)
}

func FromCastConst() T {
	return T(c)
}

func FromUnary() T {
	return -c
}

func FromBinary() T {
	return c + 1
}
`)
	cases := []struct {
		fn      string
		wantStr string
	}{
		{fn: "FromConst", wantStr: "T(2)"},
		{fn: "FromCastLit", wantStr: "T(2)"},
		{fn: "FromCastConst", wantStr: "T(2)"},
		{fn: "FromUnary", wantStr: "T(-2)"},
		{fn: "FromBinary", wantStr: "T(3)"},
	}
	for _, tc := range cases {
		t.Run(tc.fn, func(t *testing.T) {
			out, _ := evalNoArgFunc(t, itp, pkg, tc.fn)
			named, ok := ir.BareValue(out).(*elements.NamedType)
			if !ok {
				t.Fatalf("%s() bare value = %T, want *elements.NamedType", tc.fn, ir.BareValue(out))
			}
			under := named.Underlying()
			if _, doubleWrapped := ir.BareValue(under).(engine.NamedType); doubleWrapped {
				t.Errorf("%s() double-wrapped *elements.NamedType: underlying is %T", tc.fn, under)
			}
			if gotStr := ir.DefineString(pkg.File(""), named); gotStr != tc.wantStr {
				t.Errorf("%s() = %q, want %q", tc.fn, gotStr, tc.wantStr)
			}
		})
	}
}

func TestEvalIndexWithNamedIntConst(t *testing.T) {
	src := `package testpkg

type Idx int

const idx Idx = 1

func IndexArray() int32 {
	a := [3]int32{10, 20, 30}
	return a[idx]
}

func IndexSlice() int32 {
	s := []int32{10, 20, 30}
	return s[idx]
}
`
	t.Run("slice_compeval", func(t *testing.T) {
		pkg, itp, _ := buildTestInterp(t, src)
		out, _ := evalNoArgFunc(t, itp, pkg, "IndexSlice")
		if got := ir.DefineString(nil, out); got != "int32(20)" {
			t.Errorf("IndexSlice() = %q, want %q", got, "int32(20)")
		}
	})

	t.Run("array_grapheval", func(t *testing.T) {
		bld := builder.New()
		pkg := bld.NewIncrementalPackage("testpkg")
		if err := pkg.Build(src); err != nil {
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
		fn := pkg.IR().FindFunc("IndexArray").(*ir.FuncDecl)
		outs, err := grapheval.TraceAndRun(dev, fn, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("grapheval.TraceAndRun(IndexArray) unexpected error: %v", err)
		}
		if len(outs) != 1 {
			t.Fatalf("len(outs) = %d, want 1", len(outs))
		}
		hostOut, ok := outs[0].(*hostio.HostArray)
		if !ok {
			t.Fatalf("outs[0] = %T, want *hostio.HostArray", outs[0])
		}
		got, err := hostio.ToAtom[int32](hostOut)
		if err != nil {
			t.Fatalf("hostio.ToAtom[int32]() unexpected error: %v", err)
		}
		if got != 20 {
			t.Errorf("IndexArray() = %d, want 20", got)
		}
	})

	t.Run("array_bounds_check", func(t *testing.T) {
		bld := builder.New()
		oobPkg := bld.NewIncrementalPackage("oobpkg")
		err := oobPkg.Build(`package oobpkg

type Idx int

const oob Idx = 3

func IndexOOB() int32 {
	a := [3]int32{10, 20, 30}
	return a[oob]
}
`)
		if err == nil || !strings.Contains(err.Error(), "index out of range: 3 >= 3") {
			t.Fatalf("pkg.Build() error = %v, want error containing %q", err, "index out of range: 3 >= 3")
		}
	})
}
