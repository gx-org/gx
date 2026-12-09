package grapheval_test

import (
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/gobackend"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/grapheval"
)

func buildNegTestSetup(t *testing.T) (compute.Backend, *api.Device, *ir.FuncDecl, *hostio.HostArray) {
	t.Helper()
	bck, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New(\"\") unexpected error: %v", err)
	}
	t.Cleanup(bck.Finalize)

	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg
func Neg(x [2]float32) [2]float32 { return -x }`); err != nil {
		t.Fatalf("pkg.Build() unexpected error: %v", err)
	}
	fn := pkg.IR().FindFunc("Neg").(*ir.FuncDecl)

	rtm := api.NewRuntime(bck, bld)
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("rtm.Device(0) unexpected error: %v", err)
	}

	hostArr, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.Float32Type(), 2), []float32{1, 2}, 2)
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat() unexpected error: %v", err)
	}
	return bck, dev, fn, hostArr
}

func TestTraceDeviceArrayAfterFinalize(t *testing.T) {
	bck, dev, fn, hostArr := buildNegTestSetup(t)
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
	bck, dev, fn, hostArr := buildNegTestSetup(t)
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
	bck, dev, fn, hostArr := buildNegTestSetup(t)
	realDevArr, err := hostArr.ToDevice(bck, 0)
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
