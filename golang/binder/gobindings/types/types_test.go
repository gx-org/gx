package types_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes/gotype"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/src/gx/ast"
)

func mustDeviceArray[T gotype.Supported](t *testing.T, bck compute.Backend, typ ir.Type, flat []T, dims ...int) *hostio.DeviceArray {
	t.Helper()
	hostArr, err := hostio.NewHostArrayFromFlat(typ, flat, dims...)
	if err != nil {
		t.Fatalf("NewHostArrayFromFlat(%s) unexpected error: %v", typ.ReferString(nil), err)
	}
	devArr, err := hostArr.ToDevice(bck, 0)
	if err != nil {
		t.Fatalf("hostArr.ToDevice() unexpected error: %v", err)
	}
	return devArr
}

func newNamedType(name string, underlying ir.Type) *ir.NamedType {
	return &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST(name)},
		File:       &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("pkg")}},
		Underlying: ir.TypeExpr(nil, underlying),
	}
}

func expectPanic(t *testing.T, fn func(), wantSubstrings ...string) {
	t.Helper()
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		fn()
	}()
	if recovered == nil {
		t.Fatalf("expected panic containing %q, but function returned normally", wantSubstrings)
	}
	msg := fmt.Sprint(recovered)
	for _, want := range wantSubstrings {
		if !strings.Contains(msg, want) {
			t.Errorf("panic message = %q, want substring %q", msg, want)
		}
	}
	if strings.Contains(msg, "InvalidDType") {
		t.Errorf("panic message = %q, unexpectedly contains InvalidDType", msg)
	}
}

func TestNewDeviceArrayAfterFinalize(t *testing.T) {
	t.Run("float32_array_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devArr := mustDeviceArray(t, bck, irhelper.ArrayType(ir.Float32Type(), 2, 3), []float32{1, 2, 3, 4, 5, 6}, 2, 3)

		bck.Finalize()

		wrapped := types.NewDeviceArray[float32](devArr)
		if wrapped.Shape().Ok() {
			t.Errorf("wrapped.Shape().Ok() = true (%v), want false after Finalize", wrapped.Shape())
		}
		if _, err := wrapped.Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("wrapped.Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
		viaNewArray := types.NewArray[float32](devArr)
		if _, err := viaNewArray.Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewArray().Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("float32_array_buffer_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devArr := mustDeviceArray(t, bck, irhelper.ArrayType(ir.Float32Type(), 2), []float32{1, 2}, 2)

		if err := devArr.Finalize(); err != nil {
			t.Fatalf("devArr.Finalize() unexpected error: %v", err)
		}

		wrapped := types.NewDeviceArray[float32](devArr)
		if wrapped.Shape().Ok() {
			t.Errorf("wrapped.Shape().Ok() = true (%v), want false after buffer Finalize", wrapped.Shape())
		}
		if _, err := wrapped.Fetch(); err == nil {
			t.Errorf("wrapped.Fetch() succeeded after buffer Finalize, want error")
		}
	})

	t.Run("int_array_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devArr := mustDeviceArray(t, bck, irhelper.ArrayType(ir.IntType(), 2), []int{10, 20}, 2)

		bck.Finalize()

		if _, err := types.NewDeviceArray[int](devArr).Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceArray[int].Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
		if _, err := types.NewDeviceArray[int64](devArr).Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceArray[int64].Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("named_array_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		namedVec := newNamedType("MyVec", irhelper.ArrayType(ir.Float32Type(), 2))
		devArr := mustDeviceArray(t, bck, namedVec, []float32{1, 2}, 2)

		bck.Finalize()

		if _, err := types.NewDeviceArray[float32](devArr).Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceArray[float32](named).Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("scalar_as_array_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devScalar := mustDeviceArray(t, bck, ir.Float32Type(), []float32{3.5})

		bck.Finalize()

		if _, err := types.NewDeviceArray[float32](devScalar).Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceArray[float32](scalar).Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
	})
}

func TestNewDeviceAtomAfterFinalize(t *testing.T) {
	t.Run("float32_atom_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devAtom := mustDeviceArray(t, bck, ir.Float32Type(), []float32{3.5})

		bck.Finalize()

		wrapped := types.NewDeviceAtom[float32](devAtom)
		if _, err := wrapped.Fetch(); !compute.IsBackendFinalized(err) {
			t.Errorf("wrapped.Fetch() error = %v, want compute.ErrBackendFinalized", err)
		}
		if _, err := wrapped.FetchValue(); !compute.IsBackendFinalized(err) {
			t.Errorf("wrapped.FetchValue() error = %v, want compute.ErrBackendFinalized", err)
		}
		viaNewAtom := types.NewAtom[float32](devAtom)
		if _, err := viaNewAtom.FetchValue(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewAtom().FetchValue() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("float32_atom_buffer_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devAtom := mustDeviceArray(t, bck, ir.Float32Type(), []float32{3.5})

		if err := devAtom.Finalize(); err != nil {
			t.Fatalf("devAtom.Finalize() unexpected error: %v", err)
		}

		wrapped := types.NewDeviceAtom[float32](devAtom)
		if _, err := wrapped.FetchValue(); err == nil {
			t.Errorf("wrapped.FetchValue() succeeded after buffer Finalize, want error")
		}
	})

	t.Run("int_atom_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devAtom := mustDeviceArray(t, bck, ir.IntType(), []ir.Int{42})

		bck.Finalize()

		if _, err := types.NewDeviceAtom[ir.Int](devAtom).FetchValue(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceAtom[ir.Int].FetchValue() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("named_scalar_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		namedScalar := newNamedType("MyScalar", ir.Float32Type())
		devAtom := mustDeviceArray(t, bck, namedScalar, []float32{3.5})

		bck.Finalize()

		if _, err := types.NewDeviceAtom[float32](devAtom).FetchValue(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceAtom[float32](named).FetchValue() error = %v, want compute.ErrBackendFinalized", err)
		}
	})

	t.Run("zero_rank_array_backend_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		zeroRankType := ir.NewArrayType(&ast.ArrayType{}, ir.Float32Type(), ir.NewRank(nil))
		devAtom := mustDeviceArray(t, bck, zeroRankType, []float32{3.5})

		bck.Finalize()

		if _, err := types.NewDeviceAtom[float32](devAtom).FetchValue(); !compute.IsBackendFinalized(err) {
			t.Errorf("NewDeviceAtom[float32](zero-rank).FetchValue() error = %v, want compute.ErrBackendFinalized", err)
		}
	})
}

func TestNewDeviceArrayTypeMismatch(t *testing.T) {
	t.Run("before_and_after_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devArr := mustDeviceArray(t, bck, irhelper.ArrayType(ir.Int32Type(), 2), []int32{1, 2}, 2)

		expectPanic(t, func() {
			types.NewDeviceArray[float32](devArr)
		}, "shape", "Int32", "Float32")

		bck.Finalize()

		expectPanic(t, func() {
			types.NewDeviceArray[float32](devArr)
		}, "type [2]int32", "Float32")
	})

	t.Run("named_array_after_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		namedVec := newNamedType("MyIntVec", irhelper.ArrayType(ir.Int32Type(), 2))
		devArr := mustDeviceArray(t, bck, namedVec, []int32{1, 2}, 2)

		bck.Finalize()

		expectPanic(t, func() {
			types.NewDeviceArray[float32](devArr)
		}, "type pkg.MyIntVec", "Float32")
	})
}

func TestNewDeviceAtomTypeMismatch(t *testing.T) {
	t.Run("dtype_mismatch_before_and_after_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devAtom := mustDeviceArray(t, bck, ir.Int32Type(), []int32{7})

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devAtom)
		}, "shape", "Int32", "Float32")

		bck.Finalize()

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devAtom)
		}, "type int32", "Float32")
	})

	t.Run("non_scalar_before_and_after_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		devArr := mustDeviceArray(t, bck, irhelper.ArrayType(ir.Float32Type(), 2), []float32{1, 2}, 2)

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devArr)
		}, "shape", "Float32")

		bck.Finalize()

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devArr)
		}, "type [2]float32", "Float32")
	})

	t.Run("named_types_after_finalize", func(t *testing.T) {
		bck := gxtest.NewDevice(t, nil).Backend()
		namedScalar := newNamedType("MyIntScalar", ir.Int32Type())
		namedVec := newNamedType("MyFloatVec", irhelper.ArrayType(ir.Float32Type(), 2))
		devIntScalar := mustDeviceArray(t, bck, namedScalar, []int32{7})
		devFloatVec := mustDeviceArray(t, bck, namedVec, []float32{1, 2}, 2)

		bck.Finalize()

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devIntScalar)
		}, "type pkg.MyIntScalar", "Float32")

		expectPanic(t, func() {
			types.NewDeviceAtom[float32](devFloatVec)
		}, "type pkg.MyFloatVec", "Float32")
	})
}

func TestConcurrentToDeviceAndFinalize(t *testing.T) {
	hostArr := types.ArrayFloat32([]float32{1, 2, 3, 4}, 2, 2)
	hostAtom := types.Float32(3.5)

	for range 20 {
		dev := gxtest.NewDevice(t, nil)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			<-start
			if _, err := hostArr.ToDevice(dev); err != nil && !compute.IsBackendFinalized(err) {
				t.Errorf("hostArr.ToDevice() unexpected error: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			if _, err := hostAtom.SendTo(dev); err != nil && !compute.IsBackendFinalized(err) {
				t.Errorf("hostAtom.SendTo() unexpected error: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			dev.Backend().Finalize()
		}()
		close(start)
		wg.Wait()
	}
}
