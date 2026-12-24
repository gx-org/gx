package grapheval_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
)

func buildNegTestSetup(t *testing.T) (*api.Device, *ir.FuncDecl, *hostio.HostArray) {
	t.Helper()
	bld := builder.New()
	fn := gxtest.BuildFunc(t, bld, `package testpkg
func Neg(x [2]float32) [2]float32 { return -x }`, "Neg")
	dev := gxtest.NewDevice(t, bld)

	hostArr, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.Float32Type(), 2), []float32{1, 2}, 2)
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat() unexpected error: %v", err)
	}
	return dev, fn, hostArr
}

func TestTraceDeviceArrayAfterFinalize(t *testing.T) {
	dev, fn, hostArr := buildNegTestSetup(t)
	bck := dev.Backend()
	devArr, err := hostArr.ToDevice(bck, 0)
	if err != nil {
		t.Fatalf("hostArr.ToDevice() unexpected error: %v", err)
	}

	bck.Finalize()

	if _, err := grapheval.Trace(dev, fn, nil, []hostio.Value{devArr}, nil); !compute.IsBackendFinalized(err) {
		t.Fatalf("grapheval.Trace() error = %v, want compute.ErrBackendFinalized", err)
	}
}

func TestCompiledFuncRunDeviceArrayAfterFinalize(t *testing.T) {
	dev, fn, hostArr := buildNegTestSetup(t)
	bck := dev.Backend()
	devArr1, err := hostArr.ToDevice(bck, 0)
	if err != nil {
		t.Fatalf("hostArr.ToDevice() unexpected error: %v", err)
	}
	devArr2, err := hostArr.ToDevice(bck, 0)
	if err != nil {
		t.Fatalf("hostArr.ToDevice() unexpected error: %v", err)
	}

	compiled, err := grapheval.Trace(dev, fn, nil, []hostio.Value{devArr1}, nil)
	if err != nil {
		t.Fatalf("grapheval.Trace() unexpected error: %v", err)
	}

	wrongShapeHost, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.Float32Type(), 3), []float32{1, 2, 3}, 3)
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat() unexpected error: %v", err)
	}
	if _, err := compiled.Run(nil, []hostio.Value{wrongShapeHost}, nil); err == nil || !strings.Contains(err.Error(), "cannot use [3]float32 as [2]float32 for argument x") {
		t.Fatalf("compiled.Run(wrong shape) error = %v, want InputTypeError", err)
	}

	if err := devArr1.Finalize(); err != nil {
		t.Fatalf("devArr1.Finalize() unexpected error: %v", err)
	}
	if _, err := compiled.Run(nil, []hostio.Value{devArr1}, nil); err == nil || !strings.Contains(err.Error(), "finalized") {
		t.Fatalf("compiled.Run(finalized buffer) error = %v, want finalized error", err)
	}

	bck.Finalize()
	if _, err := compiled.Run(nil, []hostio.Value{devArr2}, nil); !compute.IsBackendFinalized(err) {
		t.Fatalf("compiled.Run(after Backend.Finalize) error = %v, want compute.ErrBackendFinalized", err)
	}
}

type invalidAfterInitBuffer struct {
	compute.Buffer
	invalidate bool
}

func (b *invalidAfterInitBuffer) Shape() (shapes.Shape, error) {
	if b.invalidate {
		return shapes.Invalid(), nil
	}
	return b.Buffer.Shape()
}

func TestDeviceArrayInvalidShapeError(t *testing.T) {
	dev, fn, hostArr := buildNegTestSetup(t)
	realDevArr, err := hostArr.ToDevice(dev.Backend(), 0)
	if err != nil {
		t.Fatalf("hostArr.ToDevice() unexpected error: %v", err)
	}
	buf := &invalidAfterInitBuffer{Buffer: realDevArr.Buffer()}
	invalidDevArr, err := hostio.NewDeviceArray(realDevArr.Type(), buf)
	if err != nil {
		t.Fatalf("hostio.NewDeviceArray() unexpected error: %v", err)
	}

	compiled, err := grapheval.Trace(dev, fn, nil, []hostio.Value{realDevArr}, nil)
	if err != nil {
		t.Fatalf("grapheval.Trace() unexpected error: %v", err)
	}

	buf.invalidate = true
	wantErr := "cannot get shape from *hostio.DeviceArray: invalid shape"
	if _, err := grapheval.Trace(dev, fn, nil, []hostio.Value{invalidDevArr}, nil); err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("grapheval.Trace() error = %v, want substring %q", err, wantErr)
	}
	if _, err := compiled.Run(nil, []hostio.Value{invalidDevArr}, nil); err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("compiled.Run() error = %v, want substring %q", err, wantErr)
	}
}

func tracePairAdd[T float32 | float64](t *testing.T, dev *api.Device, newPairFn, addFn *ir.FuncDecl, dtype ir.Type, sizeVal hostio.Value, want []T) {
	t.Helper()
	arrType := irhelper.ArrayType(dtype, 2)
	mustArr := func(vals ...T) *hostio.HostArray {
		t.Helper()
		arr, err := hostio.NewHostArrayFromFlat(arrType, vals, 2)
		if err != nil {
			t.Fatalf("NewHostArrayFromFlat(%v) unexpected error: %v", dtype, err)
		}
		return arr
	}
	genT := elements.NewGenType(dtype)
	pairOuts, err := grapheval.TraceAndRun(dev, newPairFn, nil, []hostio.Value{genT, sizeVal, mustArr(1, 2), mustArr(3, 4)}, nil, nil)
	if err != nil {
		t.Fatalf("TraceAndRun(NewPair[%v]) unexpected error: %v", dtype, err)
	}
	addOuts, err := grapheval.TraceAndRun(dev, addFn, pairOuts[0], []hostio.Value{genT, sizeVal, mustArr(10, 20)}, nil, nil)
	if err != nil {
		t.Fatalf("TraceAndRun(Pair[%v, 2].Add) unexpected error: %v", dtype, err)
	}
	outArr, ok := addOuts[0].(*hostio.HostArray)
	if !ok {
		t.Fatalf("Pair[%v, 2].Add output = %T, want *hostio.HostArray", dtype, addOuts[0])
	}
	got, err := hostio.Flat[T](outArr)
	if err != nil {
		t.Fatalf("hostio.Flat[%T]() unexpected error: %v", want[0], err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Pair[%v, 2].Add([10, 20]) = %v, want %v", dtype, got, want)
	}
}

func TestTraceGenericStructMethod(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg
type Floats interface { float32 | float64 }
type Pair[T Floats, Size int] struct {
	First, Second [Size]T
}
func NewPair[T Floats, Size int](a, b [Size]T) Pair[T, Size] {
	return Pair[T, Size]{First: a, Second: b}
}
func (p Pair[T, Size]) Add(x [Size]T) [Size]T {
	return p.First + p.Second + x
}`)
	dev := gxtest.NewDevice(t, bld)
	newPairFn := pkg.IR().FindFunc("NewPair").(*ir.FuncDecl)
	addFn := ir.MethodByName(pkg.IR().Decls.TypeByName("Pair"), "Add").(*ir.FuncDecl)
	sizeVal, err := hostio.AtomIntegerValue[ir.Int](ir.IntType(), 2)
	if err != nil {
		t.Fatalf("AtomIntegerValue(size) unexpected error: %v", err)
	}
	tracePairAdd(t, dev, newPairFn, addFn, ir.Float32Type(), sizeVal, []float32{14, 26})
	tracePairAdd(t, dev, newPairFn, addFn, ir.Float64Type(), sizeVal, []float64{14, 26})
	genF32 := elements.NewGenType(ir.Float32Type())
	for _, tc := range []struct {
		fn   *ir.FuncDecl
		recv hostio.Value
		args []hostio.Value
	}{
		{newPairFn, nil, []hostio.Value{elements.NewGenType(nil), sizeVal, nil, nil}},
		{newPairFn, nil, []hostio.Value{(*elements.GenericType)(nil), sizeVal, nil, nil}},
		{newPairFn, nil, []hostio.Value{genF32, sizeVal, elements.NewGenType(nil), nil}},
		{newPairFn, nil, []hostio.Value{genF32, sizeVal, (*elements.GenericType)(nil), nil}},
		{addFn, (*elements.GenericType)(nil), []hostio.Value{genF32, sizeVal, nil}},
	} {
		if _, err := grapheval.Trace(dev, tc.fn, tc.recv, tc.args, nil); err == nil || !strings.Contains(err.Error(), "cannot use *elements.GenericType as") {
			t.Errorf("Trace() error = %v, want *elements.GenericType InputTypeError", err)
		}
	}
}

func TestTraceFuncIntoGraph(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg
type floats interface { float32 | float64 }

func scale[T floats, B int](a T, x [B]T) [B]T {
	return a * x
}

func addBias[B int](x [B]float32, bias int) [B]float32 {
	return x + float32(bias)
}

func makeLit[B int]() func([B]float32) [B]float32 {
	return func(x [B]float32) [B]float32 {
		return x
	}
}

func ident[T floats, B int](x [B]T) [B]T

func fail(x [4]float32) [4]float32`)
	dev := gxtest.NewDevice(t, bld)
	fe, err := grapheval.New(dev, "caller", nil)
	if err != nil {
		t.Fatalf("grapheval.New() unexpected error: %v", err)
	}
	fitp, err := fe.Interpreter().ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatalf("Interpreter().ForFile() unexpected error: %v", err)
	}
	env := fitp.Env()

	size4Cst, err := numbers.NewConstant(ir.IntType(), int64(4))
	if err != nil {
		t.Fatalf("numbers.NewConstant(4) unexpected error: %v", err)
	}
	size4El, err := env.Engine().ElementFromHostValue(env.ExprEval(), size4Cst)
	if err != nil {
		t.Fatalf("ElementFromHostValue(4) unexpected error: %v", err)
	}

	xHost, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.Float32Type(), 4), []float32{2, 4, 6, 8}, 4)
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat(x) unexpected error: %v", err)
	}
	aHost, err := hostio.NewHostArrayFromFlat(ir.Float32Type(), []float32{3})
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat(a) unexpected error: %v", err)
	}

	t.Run("generic_main_graph", func(t *testing.T) {
		scaleFn := pkg.IR().FindFunc("scale").(*ir.FuncDecl)
		subBld := dev.Backend().Builder("scale_kernel")
		subGraph := subBld.Main()
		genArgs := []ir.Element{elements.NewGenType(ir.Float32Type()), size4El}
		args := []ir.Element{aHost, xHost}
		gotGraph, outElts, err := grapheval.TraceFuncIntoGraph(env, nil, subGraph, elements.NewFunc(scaleFn, nil), genArgs, args, nil)
		if err != nil {
			t.Fatalf("TraceFuncIntoGraph(scale) unexpected error: %v", err)
		}
		if gotGraph != subGraph || len(outElts) != 1 {
			t.Fatalf("TraceFuncIntoGraph(scale) returned graph=%v len(outElts)=%d", gotGraph, len(outElts))
		}
		exe, err := subBld.Compile()
		if err != nil {
			t.Fatalf("subBld.Compile() unexpected error: %v", err)
		}
		defer exe.Finalize()
		aDev, err := aHost.ToDevice(dev.Backend(), 0)
		if err != nil {
			t.Fatalf("aHost.ToDevice() unexpected error: %v", err)
		}
		defer aDev.Finalize()
		xDev, err := xHost.ToDevice(dev.Backend(), 0)
		if err != nil {
			t.Fatalf("xHost.ToDevice() unexpected error: %v", err)
		}
		defer xDev.Finalize()
		outs, err := exe.Execute([]compute.Buffer{aDev.Buffer(), xDev.Buffer()}, []bool{false, false}, 0)
		if err != nil {
			t.Fatalf("exe.Execute() unexpected error: %v", err)
		}
		defer outs[0].Finalize()
		got := make([]float32, 4)
		if err := outs[0].ToFlatData(got); err != nil {
			t.Fatalf("ToFlatData() unexpected error: %v", err)
		}
		if want := []float32{6, 12, 18, 24}; !slices.Equal(got, want) {
			t.Errorf("scale(3, [2, 4, 6, 8]) = %v, want %v", got, want)
		}
	})

	t.Run("isParam_false_and_nil_subgraph_closure", func(t *testing.T) {
		addBiasFn := pkg.IR().FindFunc("addBias").(*ir.FuncDecl)
		biasCst, err := numbers.NewConstant(ir.IntType(), int64(5))
		if err != nil {
			t.Fatalf("numbers.NewConstant(5) unexpected error: %v", err)
		}
		biasEl, err := env.Engine().ElementFromHostValue(env.ExprEval(), biasCst)
		if err != nil {
			t.Fatalf("ElementFromHostValue(5) unexpected error: %v", err)
		}
		closureGraph, outElts, err := grapheval.TraceFuncIntoGraph(
			env, nil, nil, elements.NewFunc(addBiasFn, nil),
			[]ir.Element{size4El}, []ir.Element{xHost, biasEl}, []bool{true, false},
		)
		if err != nil {
			t.Fatalf("TraceFuncIntoGraph(addBias) unexpected error: %v", err)
		}
		if closureGraph == nil || len(outElts) != 1 {
			t.Fatalf("TraceFuncIntoGraph(addBias) returned graph=%v len(outElts)=%d", closureGraph, len(outElts))
		}
		shaper, ok := outElts[0].(engine.EvalShaper)
		if !ok {
			t.Fatalf("outElts[0] = %T, want engine.EvalShaper", outElts[0])
		}
		sh, err := shaper.EvalShape()
		if err != nil {
			t.Fatalf("EvalShape() unexpected error: %v", err)
		}
		if want := shapes.Make(dtypes.Float32, 4); !sh.Equal(want) {
			t.Errorf("output shape = %s, want %s", sh, want)
		}
	})

	t.Run("generic_builtin", func(t *testing.T) {
		identFn := pkg.IR().FindFunc("ident").(*ir.FuncBuiltin)
		identFn.Impl = builtinImpl{name: "ident", impl: identBuiltin}
		genArgs := []ir.Element{elements.NewGenType(ir.Float32Type()), size4El}
		_, outElts, err := grapheval.TraceFuncIntoGraph(env, nil, nil, elements.NewFunc(identFn, nil), genArgs, []ir.Element{xHost}, nil)
		if err != nil {
			t.Fatalf("TraceFuncIntoGraph(ident) unexpected error: %v", err)
		}
		if len(outElts) != 1 {
			t.Fatalf("TraceFuncIntoGraph(ident) returned len(outElts)=%d, want 1", len(outElts))
		}
		shaper, ok := outElts[0].(engine.EvalShaper)
		if !ok {
			t.Fatalf("outElts[0] = %T, want engine.EvalShaper", outElts[0])
		}
		sh, err := shaper.EvalShape()
		if err != nil {
			t.Fatalf("EvalShape() unexpected error: %v", err)
		}
		if want := shapes.Make(dtypes.Float32, 4); !sh.Equal(want) {
			t.Errorf("output shape = %s, want %s", sh, want)
		}
	})

	t.Run("builtin_error_nil_call", func(t *testing.T) {
		failFn := pkg.IR().FindFunc("fail").(*ir.FuncBuiltin)
		failFn.Impl = builtinImpl{name: "fail", impl: failBuiltin}
		_, _, err := grapheval.TraceFuncIntoGraph(env, nil, nil, elements.NewFunc(failFn, nil), nil, []ir.Element{xHost}, nil)
		if err == nil || !strings.Contains(err.Error(), "builtin failed") {
			t.Errorf("TraceFuncIntoGraph(fail) error = %v, want an error containing %q", err, "builtin failed")
		}
	})

	t.Run("generic_builtin_nil_file_and_closure", func(t *testing.T) {
		identFn := pkg.IR().FindFunc("ident").(*ir.FuncBuiltin)
		identNilFile := &ir.FuncBuiltin{
			Src:   &ast.FuncDecl{Name: &ast.Ident{Name: "identNilFile"}},
			FType: identFn.FuncType(),
			Impl:  builtinImpl{name: "identNilFile", impl: identBuiltin},
		}
		genArgs := []ir.Element{elements.NewGenType(ir.Float32Type()), size4El}
		_, outElts, err := grapheval.TraceFuncIntoGraph(env, nil, nil, elements.NewFunc(identNilFile, nil), genArgs, []ir.Element{xHost}, nil)
		if err != nil {
			t.Fatalf("TraceFuncIntoGraph(identNilFile) unexpected error: %v", err)
		}
		if len(outElts) != 1 {
			t.Fatalf("TraceFuncIntoGraph(identNilFile) returned len(outElts)=%d, want 1", len(outElts))
		}
		sh, err := outElts[0].(engine.EvalShaper).EvalShape()
		if err != nil {
			t.Fatalf("EvalShape() unexpected error: %v", err)
		}
		if want := shapes.Make(dtypes.Float32, 4); !sh.Equal(want) {
			t.Errorf("identNilFile output shape = %s, want %s", sh, want)
		}

		makeLitFn := pkg.IR().FindFunc("makeLit").(*ir.FuncDecl)
		retExpr := makeLitFn.Body.List[0].(*ir.ReturnStmt).Results[0]
		if fv, isFV := retExpr.(*ir.FuncValExpr); isFV {
			retExpr = fv.X()
		}
		lit := retExpr.(*ir.FuncLit)
		frame := env.Context().PushBlockFrame()
		defer env.Context().PopFrame()
		frame.Define(makeLitFn.FType.GenParams.Fields.Fields()[0].Name, size4El)
		litEl := interp.NewFuncLit(lit, lit.FuncType(), env.Context())
		_, litOuts, err := grapheval.TraceFuncIntoGraph(env, nil, nil, litEl, nil, []ir.Element{xHost}, nil)
		if err != nil {
			t.Fatalf("TraceFuncIntoGraph(FuncLit) unexpected error: %v", err)
		}
		if len(litOuts) != 1 {
			t.Fatalf("TraceFuncIntoGraph(FuncLit) returned len(litOuts)=%d, want 1", len(litOuts))
		}
		litSh, err := litOuts[0].(engine.EvalShaper).EvalShape()
		if err != nil {
			t.Fatalf("FuncLit EvalShape() unexpected error: %v", err)
		}
		if want := shapes.Make(dtypes.Float32, 4); !litSh.Equal(want) {
			t.Errorf("FuncLit output shape = %s, want %s", litSh, want)
		}
	})

	t.Run("generic_builtin_invalid_gen_args", func(t *testing.T) {
		identFn := pkg.IR().FindFunc("ident").(*ir.FuncBuiltin)
		identFn.Impl = builtinImpl{name: "ident", impl: identBuiltin}
		for _, tc := range []struct {
			name    string
			genArgs []ir.Element
			wantErr string
		}{
			{name: "nil_gen_args", genArgs: nil, wantErr: "undefined: T"},
			{name: "nil_type_arg", genArgs: []ir.Element{nil, size4El}, wantErr: "undefined: T"},
			{name: "non_type_arg", genArgs: []ir.Element{size4El, size4El}, wantErr: "is not a type"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := grapheval.TraceFuncIntoGraph(env, nil, nil, elements.NewFunc(identFn, nil), tc.genArgs, []ir.Element{xHost}, nil)
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("TraceFuncIntoGraph(ident) error = %v, want error containing %q", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("builtin_error_call_src", func(t *testing.T) {
		failFn := pkg.IR().FindFunc("fail").(*ir.FuncBuiltin)
		failFn.Impl = builtinImpl{name: "fail", impl: failBuiltin}
		pos := failFn.Node().Pos()
		wantPos := pkg.IR().File("").FileSet().Position(pos).String()

		callWithPos := &ir.FuncCallExpr{Src: &ast.CallExpr{Fun: &ast.Ident{NamePos: pos, Name: "fail"}}}
		_, _, err := grapheval.TraceFuncIntoGraph(env, callWithPos, nil, elements.NewFunc(failFn, nil), nil, []ir.Element{xHost}, nil)
		if err == nil || !strings.Contains(err.Error(), "builtin failed") || !strings.Contains(err.Error(), wantPos) {
			t.Errorf("TraceFuncIntoGraph(callWithPos) error = %v, want error containing %q and %q", err, "builtin failed", wantPos)
		}

		callNilFun := &ir.FuncCallExpr{Src: &ast.CallExpr{}, Callee: ir.NewFuncValExpr(&ir.Ident{}, failFn)}
		_, _, err = grapheval.TraceFuncIntoGraph(env, callNilFun, nil, elements.NewFunc(failFn, nil), nil, []ir.Element{xHost}, nil)
		if err == nil || !strings.Contains(err.Error(), "builtin failed") {
			t.Errorf("TraceFuncIntoGraph(callNilFun) error = %v, want error containing %q", err, "builtin failed")
		}
		if callNilFun.Src.Fun != nil {
			t.Errorf("callNilFun.Src.Fun mutated to %v, want nil", callNilFun.Src.Fun)
		}
	})
}

type builtinImpl struct {
	name string
	impl elements.FuncBuiltin
}

func (b builtinImpl) Name() string { return b.name }

func (b builtinImpl) BuildFuncType(_ ir.TypeEval, call *ir.FuncCallExpr) (*ir.FuncType, error) {
	return call.Callee.Func().FuncType(), nil
}

func (b builtinImpl) Implementation() any { return b.impl }

// identBuiltin returns its argument. Like the builtins of the standard
// library, it takes its result type from the type of the function that it is
// called with.
func identBuiltin(env *engine.Env, _ *ir.FuncCallExpr, fType *ir.FuncType, _ ir.Element, _, args []ir.Element) ([]ir.Element, error) {
	mat := env.Engine().(materialise.Materialiser)
	node, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, node, fType.Results.Type())
}

func failBuiltin(*engine.Env, *ir.FuncCallExpr, *ir.FuncType, ir.Element, []ir.Element, []ir.Element) ([]ir.Element, error) {
	return nil, errors.New("builtin failed")
}
