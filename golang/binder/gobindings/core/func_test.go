// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package core_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/gobackend"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/binder/gobindings/core"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/materialise"
)

// eagerBackend is a backend only supporting eager evaluation.
// The graphs evaluating the values of generic parameters are built by the embedded backend.
type eagerBackend struct {
	compute.Backend
}

var _ eagereval.EagerBackend = (*eagerBackend)(nil)

func (*eagerBackend) ToElement(compute.Value, ir.Type) (eagereval.NumericalNode, error) {
	return nil, compute.ErrNotImplemented
}

func TestBuildGenEagerBackend(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

func Zeros[N int]() [N]float32 {
	return [N]float32{}
}
`)
	goBackend, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New() failed: %v", err)
	}
	t.Cleanup(goBackend.Finalize)
	dev, err := api.NewRuntime(&eagerBackend{Backend: goBackend}, bld).Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
	fn, err := core.NewDeviceSetup(dev, nil).PackageSetup(pkg).NewFunc("", "Zeros")
	if err != nil {
		t.Fatalf("NewFunc(%q, %q) failed: %v", "", "Zeros", err)
	}
	// Eager backends cannot compile graphs: a generic function is specialised for the values
	// of its generic parameters but cannot be compiled ahead of time.
	spec, err := fn.BuildGen(types.Int(3).Bridge().GXValue())
	if err != nil {
		t.Fatalf("BuildGen(N=3) failed: %v", err)
	}
	if got := spec.FuncType().GenParams.Fields.Len(); got != 0 {
		t.Errorf("BuildGen(N=3).FuncType() has %d generic parameter(s), want 0", got)
	}
	_, err = spec.Compile()
	if want := "does not support graph compilation"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("BuildGen(N=3).Compile() returned error %v, want an error containing %q", err, want)
	}
}

// TestInferNumArgs checks that inferring the generic parameters of a function returns an error
// when the number of arguments does not match the number of parameters.
func TestInferNumArgs(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

func Add[N int](x, y [N]float32) [N]float32 {
	return x + y
}
`)
	dev := gxtest.NewDevice(t, bld)
	fn, err := core.NewDeviceSetup(dev, nil).PackageSetup(pkg).NewFunc("", "Add")
	if err != nil {
		t.Fatalf("NewFunc(%q, %q) failed: %v", "", "Add", err)
	}
	x := types.ArrayFloat32([]float32{1, 2, 3}).Bridge().GXValue()
	tests := []struct {
		name    string
		args    []hostio.Value
		wantErr string
	}{
		{
			name:    "too few arguments",
			args:    []hostio.Value{x},
			wantErr: "got 1 argument(s) but want 2",
		},
		{
			name:    "too many arguments",
			args:    []hostio.Value{x, x, x},
			wantErr: "got 3 argument(s) but want 2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fn.Infer(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Infer() returned error %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}

type tracingEagerBackend struct{ compute.Backend }

func (*tracingEagerBackend) ToElement(val compute.Value, tp ir.Type) (eagereval.NumericalNode, error) {
	return &tracingEagerNode{typ: tp, val: val}, nil
}

type tracingEagerNode struct {
	eagereval.NumericalNode
	typ ir.Type
	val compute.Value
}

func (n *tracingEagerNode) Type() ir.Type        { return n.typ }
func (n *tracingEagerNode) Value() compute.Value { return n.val }
func (n *tracingEagerNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}

type traceFunc func(*ir.File, *ir.FuncCallExpr, []hostio.Value) error

func (f traceFunc) Trace(file *ir.File, call *ir.FuncCallExpr, vals []hostio.Value) error {
	return f(file, call, vals)
}

func TestFuncNoCacheRunTracer(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

func TraceScalar() int32 {
	trace(int32(7))
	return 7
}

func TraceGeneric[N int](x [N]float32) [N]float32 {
	trace("array", x)
	return x
}
`)
	goBackend, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New() failed: %v", err)
	}
	t.Cleanup(goBackend.Finalize)
	dev, err := api.NewRuntime(&tracingEagerBackend{Backend: goBackend}, bld).Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
	pkgSetup := core.NewDeviceSetup(dev, nil).PackageSetup(pkg)
	newFn := func(name string) core.Func {
		t.Helper()
		fn, err := pkgSetup.NewFunc("", name)
		if err != nil {
			t.Fatalf("NewFunc(%q) failed: %v", name, err)
		}
		return fn
	}
	var calls [][]hostio.Value
	rec := traceFunc(func(_ *ir.File, _ *ir.FuncCallExpr, vals []hostio.Value) error {
		calls = append(calls, vals)
		return nil
	})
	if outs, err := newFn("TraceScalar").Run(nil, nil, rec); err != nil || len(outs) != 1 {
		t.Fatalf("Run() = (%d outs, %v), want (1 out, nil)", len(outs), err)
	}
	if len(calls) != 1 || len(calls[0]) != 1 {
		t.Fatalf("got calls = %v, want 1 scalar trace call", calls)
	}
	if n, ok := calls[0][0].(*tracingEagerNode); !ok || n.Type().Kind() != ir.Int32Type().Kind() {
		t.Errorf("calls[0][0] = %T, want int32 *tracingEagerNode", calls[0][0])
	}
	calls = nil
	spec, err := newFn("TraceGeneric").BuildGen(types.Int(2).Bridge().GXValue())
	if err != nil {
		t.Fatalf("BuildGen(N=2) failed: %v", err)
	}
	x := types.ArrayFloat32([]float32{1, 2}).Bridge().GXValue()
	if _, err := spec.Run(nil, []hostio.Value{x}, rec); err != nil {
		t.Fatalf("spec.Run() failed: %v", err)
	}
	if len(calls) != 1 || len(calls[0]) != 2 {
		t.Fatalf("got calls = %v, want 1 call with 2 values", calls)
	}
	if s, ok := calls[0][0].(*elements.String); !ok || s.String() != "array" {
		t.Errorf("calls[0][0] = %v (%T), want string %q", calls[0][0], calls[0][0], "array")
	}
	if _, ok := calls[0][1].(*tracingEagerNode); !ok {
		t.Errorf("calls[0][1] = %T, want *tracingEagerNode", calls[0][1])
	}
	wantErr := errors.New("trace callback failed")
	if _, err := newFn("TraceScalar").Run(nil, nil, traceFunc(func(*ir.File, *ir.FuncCallExpr, []hostio.Value) error { return wantErr })); !errors.Is(err, wantErr) {
		t.Fatalf("Run() error = %v, want %v", err, wantErr)
	}
}
