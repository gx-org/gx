package grapheval_test

import (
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
