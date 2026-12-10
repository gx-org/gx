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
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/notimplemented"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/golang/binder/gobindings/core"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/interp/eagereval"
)

// eagerBackend is a backend only supporting eager evaluation.
type eagerBackend struct {
	notimplemented.Backend
}

var _ eagereval.EagerBackend = (*eagerBackend)(nil)

func (*eagerBackend) ToElement(compute.Value, ir.Type) (eagereval.NumericalNode, error) {
	return nil, compute.ErrNotImplemented
}

func TestBuildGenEagerBackend(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

func Zeros[N int]() [N]float32 {
	return [N]float32{}
}
`); err != nil {
		t.Fatalf("pkg.Build() failed: %v", err)
	}
	dev, err := api.NewRuntime(&eagerBackend{}, bld).Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
	fn, err := core.NewDeviceSetup(dev, nil).PackageSetup(pkg).NewFunc("", "Zeros")
	if err != nil {
		t.Fatalf("NewFunc(%q, %q) failed: %v", "", "Zeros", err)
	}
	// Eager backends cannot compile graphs, so a generic function cannot be built
	// ahead of time for the values of its generic parameters.
	_, err = fn.BuildGen(types.Int(3).Bridge().GXValue())
	if want := "does not support graph compilation"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("BuildGen(N=3) returned error %v, want an error containing %q", err, want)
	}
}

// TestInferNumArgs checks that inferring the generic parameters of a function returns an error
// when the number of arguments does not match the number of parameters.
func TestInferNumArgs(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

func Add[N int](x, y [N]float32) [N]float32 {
	return x + y
}
`); err != nil {
		t.Fatalf("pkg.Build() failed: %v", err)
	}
	rtm, err := backend.New(bld)
	if err != nil {
		t.Fatalf("backend.New() failed: %v", err)
	}
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %v", err)
	}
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
