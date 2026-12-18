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
	"slices"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/gobackend"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/binder/gobindings/core"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/materialise"
	gxtesting "github.com/gx-org/gx/tests/testing"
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

func newEagerDevice(t *testing.T, bld *builder.Builder) *api.Device {
	t.Helper()
	goBackend, err := gobackend.New("")
	if err != nil {
		t.Fatalf("gobackend.New() failed: %v", err)
	}
	t.Cleanup(goBackend.Finalize)
	dev, err := api.NewRuntime(&eagerBackend{Backend: goBackend}, bld).Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
	return dev
}

func buildPackage(t *testing.T, bld *builder.Builder, path string) importers.Package {
	t.Helper()
	pkg, err := bld.Build(path)
	if err != nil {
		t.Fatalf("bld.Build(%q) failed: %v", path, err)
	}
	return pkg
}

func TestBuildGenEagerBackend(t *testing.T) {
	bld := gxtesting.NewBuilderStaticSource()
	pkg := buildPackage(t, bld, "github.com/gx-org/gx/tests/bindings/generics")
	dev := newEagerDevice(t, bld)
	fn, err := core.NewDeviceSetup(dev, nil).PackageSetup(pkg).NewFunc("", "ZeroVecF32")
	if err != nil {
		t.Fatalf("NewFunc(%q, %q) failed: %v", "", "ZeroVecF32", err)
	}
	// Eager backends cannot compile graphs: a generic function is specialised for the values
	// of its generic parameters but cannot be compiled ahead of time.
	spec, err := fn.BuildGen(types.Int(3).Bridge().GXValue())
	if err != nil {
		t.Fatalf("BuildGen(Size=3) failed: %v", err)
	}
	if got := spec.FuncType().GenParams.Fields.Len(); got != 0 {
		t.Errorf("BuildGen(Size=3).FuncType() has %d generic parameter(s), want 0", got)
	}
	_, err = spec.Compile()
	if want := "does not support graph compilation"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("BuildGen(Size=3).Compile() returned error %v, want an error containing %q", err, want)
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

func callFunc(t *testing.T, pkgSetup *core.PackageCompileSetup, name string, args ...hostio.Value) hostio.Value {
	t.Helper()
	fn, err := pkgSetup.NewFunc("", name)
	if err != nil {
		t.Fatalf("NewFunc(%q) failed: %v", name, err)
	}
	outs, err := fn.Run(nil, args, nil)
	if err != nil {
		t.Fatalf("%s() failed: %v", name, err)
	}
	return outs[0]
}

func newMethod(t *testing.T, setup *core.PackageCompileSetup, named *ir.NamedType, decl *ir.FuncDecl) core.Func {
	t.Helper()
	fn, err := setup.NewMethodFromDecl(named, decl)
	if err != nil {
		t.Fatalf("NewMethodFromDecl(%s) failed: %v", decl.Name(), err)
	}
	return fn
}

func toHostArray(t *testing.T, val hostio.Value) *hostio.HostArray {
	t.Helper()
	hostVals, err := hostio.ToHost([]hostio.Value{val})
	if err != nil {
		t.Fatalf("hostio.ToHost() failed: %v", err)
	}
	return hostVals[0].(*hostio.HostArray)
}

func assertFloat32s(t *testing.T, label string, val hostio.Value, want []float32) {
	t.Helper()
	got, err := hostio.Flat[float32](toHostArray(t, val))
	if err != nil {
		t.Fatalf("hostio.Flat[float32]() failed: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func TestNewMethodFromDecl(t *testing.T) {
	bld := gxtesting.NewBuilderStaticSource()
	basicPkg := buildPackage(t, bld, "github.com/gx-org/gx/tests/bindings/basic")
	genPkg := buildPackage(t, bld, "github.com/gx-org/gx/tests/bindings/generics")

	devSetup := core.NewDeviceSetup(gxtest.NewDevice(t, bld), nil)
	basicSetup := devSetup.PackageSetup(basicPkg)
	genSetup := devSetup.PackageSetup(genPkg)

	basicVal := callFunc(t, basicSetup, "New")
	basicNamed := basicVal.Type().(*ir.NamedType)
	basicAddDecl := ir.MethodByName(basicNamed, "Add").(*ir.FuncDecl)

	t.Run("non_generic_struct", func(t *testing.T) {
		fn := newMethod(t, basicSetup, basicNamed, basicAddDecl)
		outs, err := fn.Run(basicVal, []hostio.Value{basicVal}, nil)
		if err != nil {
			t.Fatalf("Basic.Add() failed: %v", err)
		}
		got, err := hostio.ToAtom[int32](toHostArray(t, outs[0]))
		if err != nil {
			t.Fatalf("hostio.ToAtom[int32]() failed: %v", err)
		}
		if want := int32(4); got != want {
			t.Errorf("Basic.Add(basicVal) = %d, want %d", got, want)
		}
	})

	stVecDeclType := genPkg.IR().Decls.TypeByName("StVec")
	scaledDecl := ir.MethodByName(stVecDeclType, "Scaled").(*ir.FuncDecl)

	t.Run("unspecialised_generic_struct", func(t *testing.T) {
		fn := newMethod(t, genSetup, stVecDeclType, scaledDecl)
		if got, want := fn.FuncType().GenParams.Fields.Len(), 1; got != want {
			t.Errorf("StVec.Scaled GenParams len = %d, want %d", got, want)
		}
	})

	stVecVal := callFunc(t, genSetup, "NewStVec", types.Int(3).Bridge().GXValue(), types.ArrayFloat32([]float32{1, 2, 3}).Bridge().GXValue())
	stVecNamed := stVecVal.Type().(*ir.NamedType)
	scaleByFirstDecl := ir.MethodByName(stVecNamed, "ScaleByFirst").(*ir.FuncDecl)

	t.Run("non_type_generic_struct", func(t *testing.T) {
		scaledFn := newMethod(t, genSetup, stVecNamed, scaledDecl)
		if got := scaledFn.FuncType().GenParams.Fields.Len(); got != 0 {
			t.Errorf("specialised StVec.Scaled GenParams len = %d, want 0", got)
		}
		outs, err := scaledFn.Run(stVecVal, []hostio.Value{types.Float32(2).Bridge().GXValue()}, nil)
		if err != nil {
			t.Fatalf("StVec.Scaled(2) failed: %v", err)
		}
		assertFloat32s(t, "StVec.Scaled(2)", outs[0], []float32{2, 4, 6})

		// Method with its own generic parameter preserves it for Infer / BuildGen.
		scaleByFirstFn := newMethod(t, genSetup, stVecNamed, scaleByFirstDecl)
		if got, want := scaleByFirstFn.FuncType().GenParams.Fields.Len(), 1; got != want {
			t.Fatalf("specialised StVec.ScaleByFirst GenParams len = %d, want %d", got, want)
		}
		vecArg := types.ArrayFloat32([]float32{3, 9, 10}).Bridge().GXValue()
		inferred, err := scaleByFirstFn.Infer([]hostio.Value{vecArg})
		if err != nil {
			t.Fatalf("StVec.ScaleByFirst.Infer() failed: %v", err)
		}
		specFn, err := scaleByFirstFn.BuildGen(inferred[0])
		if err != nil {
			t.Fatalf("StVec.ScaleByFirst.BuildGen() failed: %v", err)
		}
		outs, err = specFn.Run(stVecVal, []hostio.Value{vecArg}, nil)
		if err != nil {
			t.Fatalf("StVec.ScaleByFirst([3, 9, 10]) failed: %v", err)
		}
		assertFloat32s(t, "StVec.ScaleByFirst([3, 9, 10])", outs[0], []float32{3, 6, 9})
	})

	pairVal := callFunc(t, genSetup, "NewVecPairF32")
	pairNamed := pairVal.Type().(*ir.NamedType)
	vecPairAddDecl := ir.MethodByName(pairNamed, "Add").(*ir.FuncDecl)

	t.Run("type_generic_struct", func(t *testing.T) {
		addFn := newMethod(t, genSetup, pairNamed, vecPairAddDecl)
		if got := addFn.FuncType().GenParams.Fields.Len(); got != 0 {
			t.Errorf("specialised VecPair.Add GenParams len = %d, want 0", got)
		}
		_, paramDType := ir.Shape(addFn.FuncType().Params.Fields()[0].Type())
		if got, want := paramDType.Kind(), ir.Float32Type().Kind(); got != want {
			t.Errorf("specialised VecPair.Add param 0 dtype = %v, want %v", got, want)
		}
		xArg := types.ArrayFloat32([]float32{10, 20}).Bridge().GXValue()
		outs, err := addFn.Run(pairVal, []hostio.Value{xArg}, nil)
		if err != nil {
			t.Fatalf("VecPair.Add([10, 20]) failed: %v", err)
		}
		assertFloat32s(t, "VecPair.Add([10, 20])", outs[0], []float32{14, 26})
	})

	t.Run("eager_backend", func(t *testing.T) {
		eagerSetup := core.NewDeviceSetup(newEagerDevice(t, bld), nil).PackageSetup(genPkg)
		unspecFn := newMethod(t, eagerSetup, stVecDeclType, scaledDecl)
		if got, want := unspecFn.FuncType().GenParams.Fields.Len(), 1; got != want {
			t.Errorf("unspecialised StVec.Scaled GenParams len = %d, want %d", got, want)
		}
		scaledFn := newMethod(t, eagerSetup, stVecNamed, scaledDecl)
		if got := scaledFn.FuncType().GenParams.Fields.Len(); got != 0 {
			t.Errorf("specialised StVec.Scaled GenParams len = %d, want 0", got)
		}
		_, err := scaledFn.Compile()
		if want := "does not support graph compilation"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewMethodFromDecl(specialised StVec.Scaled).Compile() error = %v, want substring %q", err, want)
		}
	})

	t.Run("errors", func(t *testing.T) {
		unevaluableRecv := genPkg.IR().FindFunc("NewStVec").(*ir.FuncDecl).FuncType().Results.Fields()[0].Type().(*ir.NamedType)
		tests := []struct {
			name    string
			named   *ir.NamedType
			decl    *ir.FuncDecl
			wantErr string
		}{
			{
				name:    "unevaluable_receiver_generic_arg",
				named:   unevaluableRecv,
				decl:    scaledDecl,
				wantErr: "cannot evaluate",
			},
			{
				name:    "mismatched_receiver_generic_arg",
				named:   pairNamed,
				decl:    scaledDecl,
				wantErr: "cannot use",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := genSetup.NewMethodFromDecl(tc.named, tc.decl); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("NewMethodFromDecl() error = %v, want substring %q", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("leading_generic_values_guards", func(t *testing.T) {
		t.Run("nil_receiver", func(t *testing.T) {
			fn := newMethod(t, genSetup, nil, scaledDecl)
			if got, want := fn.FuncType().GenParams.Fields.Len(), 1; got != want {
				t.Errorf("NewMethodFromDecl(nil, StVec.Scaled) GenParams len = %d, want %d", got, want)
			}
		})

		t.Run("nil_decl_func_type", func(t *testing.T) {
			fn := newMethod(t, genSetup, stVecNamed, &ir.FuncDecl{})
			if got := fn.FuncType(); got != nil {
				t.Errorf("NewMethodFromDecl(stVecNamed, empty decl).FuncType() = %v, want nil", got)
			}
		})

		t.Run("nil_slot_before_trailing_value", func(t *testing.T) {
			sparseStVec := *stVecNamed
			sparseStVec.GenParams.Values = []ir.GenericValue{nil, stVecNamed.GenParams.Values[0]}
			fn := newMethod(t, genSetup, &sparseStVec, scaleByFirstDecl)
			if got, want := fn.FuncType().GenParams.Fields.Len(), 2; got != want {
				t.Errorf("NewMethodFromDecl(sparse StVec, ScaleByFirst) GenParams len = %d, want %d", got, want)
			}

			partialPair := *pairNamed
			partialPair.GenParams.Values = []ir.GenericValue{pairNamed.GenParams.Values[0], nil}
			addFn := newMethod(t, genSetup, &partialPair, vecPairAddDecl)
			if got, want := addFn.FuncType().GenParams.Fields.Len(), 1; got != want {
				t.Fatalf("NewMethodFromDecl(partial VecPair, Add) GenParams len = %d, want %d", got, want)
			}
			if got, want := addFn.FuncType().GenParams.Fields.Fields()[0].Name.Name, "Size"; got != want {
				t.Errorf("remaining generic param = %q, want %q", got, want)
			}
		})

		t.Run("capped_at_decl_gen_params", func(t *testing.T) {
			extraValuesStVec := *stVecNamed
			extraValuesStVec.GenParams.Values = []ir.GenericValue{stVecNamed.GenParams.Values[0], stVecNamed.GenParams.Values[0]}
			scaledFn := newMethod(t, genSetup, &extraValuesStVec, scaledDecl)
			if got := scaledFn.FuncType().GenParams.Fields.Len(); got != 0 {
				t.Errorf("NewMethodFromDecl(extra-values StVec, Scaled) GenParams len = %d, want 0", got)
			}
			outs, err := scaledFn.Run(stVecVal, []hostio.Value{types.Float32(2).Bridge().GXValue()}, nil)
			if err != nil {
				t.Fatalf("StVec.Scaled(2) failed: %v", err)
			}
			assertFloat32s(t, "StVec.Scaled(2)", outs[0], []float32{2, 4, 6})

			basicAddFn := newMethod(t, basicSetup, stVecNamed, basicAddDecl)
			if got := basicAddFn.FuncType().GenParams.Fields.Len(); got != 0 {
				t.Errorf("NewMethodFromDecl(stVecNamed, Basic.Add) GenParams len = %d, want 0", got)
			}
		})
	})
}
