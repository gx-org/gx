package grapheval_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/grapheval"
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
