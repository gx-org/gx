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

package control_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/notimplemented"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/control/testdata"
	"github.com/gx-org/gx/stdlib"
)

func TestControl(t *testing.T) {
	testbuild.RunFactory(t, []importers.Importer{
		stdlib.Importer(),
	}, testdata.Sources)
}

type eagerBackend struct {
	notimplemented.Backend
}

var _ eagereval.EagerBackend = (*eagerBackend)(nil)

func (b *eagerBackend) Builder(string) compute.Builder { return &eagerBuilder{} }

func (b *eagerBackend) ToElement(val compute.Value, tp ir.Type) (eagereval.NumericalNode, error) {
	n, ok := val.(*eagerNode)
	if !ok {
		return nil, compute.ErrNotImplemented
	}
	res := &eagerNode{typ: tp, arr: n.arr, err: n.err}
	var err error
	switch s := n.flat.(type) {
	case []bool:
		res.arr, err = hostio.NewHostArrayFromFlat(tp, s, n.dims...)
	case []int32:
		res.arr, err = hostio.NewHostArrayFromFlat(tp, s, n.dims...)
	}
	return res, err
}

type eagerBuilder struct {
	notimplemented.Builder
}

func (b *eagerBuilder) Main() compute.Function { return &eagerFunction{bld: b} }

type eagerFunction struct {
	notimplemented.Function
	bld *eagerBuilder
}

func (f *eagerFunction) Builder() compute.Builder { return f.bld }

func (f *eagerFunction) Constant(flat any, dims ...int) (compute.Value, error) {
	return &eagerNode{flat: flat, dims: dims}, nil
}

type eagerNode struct {
	eagereval.NumericalNode
	typ  ir.Type
	arr  *hostio.HostArray
	flat any
	dims []int
	err  error
}

func (n *eagerNode) Type() ir.Type        { return n.typ }
func (n *eagerNode) Value() compute.Value { return n }
func (n *eagerNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}
func (n *eagerNode) ToHostArray() (*hostio.HostArray, error) {
	if n.arr != nil || n.err != nil {
		return n.arr, n.err
	}
	return nil, errors.New("missing host array")
}
func (n *eagerNode) ToAtom() (any, error) {
	arr, err := n.ToHostArray()
	if err != nil {
		return nil, err
	}
	return arr.ToAtom()
}
func (n *eagerNode) SourceString(*ir.File) string { return "eagerNode" }
func (n *eagerNode) DefineString(*ir.File) string { return "eagerNode" }

func TestIfHost(t *testing.T) {
	const src = `package testpkg

import "control"

func branchTrue() int32  { return 11 }
func branchFalse() int32 { return 22 }

func IfConst() (int32, int32) {
	return control.If(1 < 2, func() int32 { return 7 }, func() int32 { return 9 }),
		control.If(false, func() int32 { return 7 }, func() int32 { return 9 })
}

func IfRuntime(pred bool) (int32, int32, int32) {
	a := control.If(pred, branchTrue, branchFalse)
	b, c := control.If(pred, func() (int32, int32) { return 10, 100 }, func() (int32, int32) { return 20, 200 })
	return a, b, c
}

func IfShortCircuit(pred, badPred bool) int32 {
	return control.If(pred, func() int32 { return 42 }, func() int32 {
		return control.If(badPred, func() int32 { return 1 }, func() int32 { return 2 })
	})
}
`
	bld := builder.New(stdlib.Importer())
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build() failed: %v", err)
	}
	dev, err := api.NewRuntime(&eagerBackend{}, bld).Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
	run := func(name string, args ...hostio.Value) ([]hostio.Value, error) {
		return eagereval.Run(dev, pkg.IR().FindFunc(name).(*ir.FuncDecl), nil, args, nil, nil)
	}
	boolVal := func(v bool) *hostio.HostArray {
		arr, err := hostio.AtomBoolValue(ir.BoolType(), v)
		if err != nil {
			t.Fatal(err)
		}
		return arr
	}
	checkInt32s := func(name string, args []hostio.Value, wants ...int32) {
		t.Helper()
		outs, err := run(name, args...)
		if err != nil || len(outs) != len(wants) {
			t.Fatalf("%s failed: outs=%v (len=%d, want %d), err=%v", name, outs, len(outs), len(wants), err)
		}
		for i, want := range wants {
			arr, ok := outs[i].(*hostio.HostArray)
			if !ok {
				if arr, err = outs[i].(*eagerNode).ToHostArray(); err != nil {
					t.Fatalf("%s[%d].ToHostArray(): %v", name, i, err)
				}
			}
			if got, err := hostio.ToAtom[int32](arr); err != nil || got != want {
				t.Errorf("%s[%d] = (%v, %v), want (%d, nil)", name, i, got, err, want)
			}
		}
	}

	checkInt32s("IfConst", nil, 7, 9)
	checkInt32s("IfRuntime", []hostio.Value{boolVal(true)}, 11, 10, 100)
	checkInt32s("IfRuntime", []hostio.Value{boolVal(false)}, 22, 20, 200)

	badPred := &eagerNode{typ: ir.BoolType(), err: errors.New("symbolic tensor")}
	checkInt32s("IfShortCircuit", []hostio.Value{boolVal(true), badPred}, 42)

	nonScalar, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.BoolType(), 2), []bool{true, false}, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []hostio.Value{badPred, &eagerNode{typ: ir.BoolType(), arr: nonScalar}} {
		if _, err := run("IfRuntime", arg); err == nil || !strings.Contains(err.Error(), "cannot evaluate control.If condition on the host") {
			t.Errorf("IfRuntime(%v) error = %v, want host condition error", arg, err)
		}
	}
}
