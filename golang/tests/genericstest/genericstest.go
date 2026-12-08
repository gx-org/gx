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

// Package genericstest tests the Go bindings of the generics GX package.
package genericstest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/tests/bindings/generics/generics_go_gx"
	gxtesting "github.com/gx-org/gx/tests/testing"
)

var generics *generics_go_gx.PackageHandle

// TestNewUseS checks that UseS is exported even if its private field uses a generic type.
func TestNewUseS(t *testing.T) {
	generics.Types.NewUseS()
}

// TestNewUseGenTag checks that UseGenTag and ConcreteFloat are exported.
func TestNewUseGenTag(t *testing.T) {
	generics.Types.NewUseGenTag()
	generics.Types.NewConcreteFloat()
}

// TestTakeConcreteArray checks calling a function taking a non-atomic array of a concrete named type.
func TestTakeConcreteArray(t *testing.T) {
	got, err := generics.Funcs.TakeConcreteArray(types.ArrayFloat32([]float32{3.5, 7}))
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if val, want := gxtesting.FetchAtom(t, got), float32(3.5); val != want {
		t.Errorf("got %v but want %v", val, want)
	}
}

// TestVecF32 checks calling a function with a generic axis length.
func TestVecF32(t *testing.T) {
	vec, err := generics.Funcs.ZeroVecF32.Spec(3)()
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got, want := vec.Shape().Dimensions, []int{3}; !cmp.Equal(got, want) {
		t.Errorf("got shape %v but want %v", got, want)
	}
	if got, want := gxtesting.FetchArray(t, vec), []float32{0, 0, 0}; !cmp.Equal(got, want) {
		t.Errorf("got %v but want %v", got, want)
	}
}

// TestArrayF32 checks calling a function with a generic shape.
func TestArrayF32(t *testing.T) {
	array, err := generics.Funcs.ZeroArrayF32.Spec([]int{2, 3})()
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got, want := array.Shape().Dimensions, []int{2, 3}; !cmp.Equal(got, want) {
		t.Errorf("got shape %v but want %v", got, want)
	}
	if got, want := gxtesting.FetchArray(t, array), []float32{0, 0, 0, 0, 0, 0}; !cmp.Equal(got, want) {
		t.Errorf("got %v but want %v", got, want)
	}
}

// TestCstVecF32 checks calling a function with a generic axis length and a parameter.
// The function is compiled once and then called with different values.
func TestCstVecF32(t *testing.T) {
	cstVecF32 := generics.Funcs.CstVecF32.Spec(3)
	for _, c := range []float32{2, -1} {
		vec, err := cstVecF32(types.Float32(c))
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := vec.Shape().Dimensions, []int{3}; !cmp.Equal(got, want) {
			t.Errorf("CstVecF32(%v): got shape %v but want %v", c, got, want)
		}
		if got, want := gxtesting.FetchArray(t, vec), []float32{c, c, c}; !cmp.Equal(got, want) {
			t.Errorf("CstVecF32(%v): got %v but want %v", c, got, want)
		}
	}
}

// TestCstArrayF32 checks calling a function with a generic shape and a parameter.
// The function is compiled once and then called with different values.
func TestCstArrayF32(t *testing.T) {
	cstArrayF32 := generics.Funcs.CstArrayF32.Spec([]int{2, 3})
	for _, c := range []float32{2, -1} {
		array, err := cstArrayF32(types.Float32(c))
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := array.Shape().Dimensions, []int{2, 3}; !cmp.Equal(got, want) {
			t.Errorf("CstArrayF32(%v): got shape %v but want %v", c, got, want)
		}
		if got, want := gxtesting.FetchArray(t, array), []float32{c, c, c, c, c, c}; !cmp.Equal(got, want) {
			t.Errorf("CstArrayF32(%v): got %v but want %v", c, got, want)
		}
	}
}

// TestAddVecF32 checks calling a function with array parameters
// whose axis length is a generic parameter.
// The function is compiled once and then called with different values.
func TestAddVecF32(t *testing.T) {
	addVecF32 := generics.Funcs.AddVecF32.Spec(3)
	for _, c := range []float32{2, -1} {
		vec, err := addVecF32(
			types.ArrayFloat32([]float32{1, 2, 3}),
			types.ArrayFloat32([]float32{c, c, c}),
		)
		if err != nil {
			t.Errorf("AddVecF32(3)([1 2 3], [%v %v %v]) failed: %+v", c, c, c, err)
			continue
		}
		if got, want := gxtesting.FetchArray(t, vec), []float32{1 + c, 2 + c, 3 + c}; !cmp.Equal(got, want) {
			t.Errorf("AddVecF32(%v): got %v but want %v", c, got, want)
		}
	}
}

// TestAddArrayF32 checks calling a function with array parameters
// whose shape is a generic parameter.
// The function is compiled once and then called with different values.
func TestAddArrayF32(t *testing.T) {
	addArrayF32 := generics.Funcs.AddArrayF32.Spec([]int{2, 3})
	for _, c := range []float32{2, -1} {
		array, err := addArrayF32(
			types.ArrayFloat32([]float32{1, 2, 3, 4, 5, 6}, 2, 3),
			types.ArrayFloat32([]float32{c, c, c, c, c, c}, 2, 3),
		)
		if err != nil {
			t.Errorf("AddArrayF32([2 3])([[1 2 3] [4 5 6]], %v) failed: %+v", c, err)
			continue
		}
		if got, want := array.Shape().Dimensions, []int{2, 3}; !cmp.Equal(got, want) {
			t.Errorf("AddArrayF32(%v): got shape %v but want %v", c, got, want)
		}
		if got, want := gxtesting.FetchArray(t, array), []float32{1 + c, 2 + c, 3 + c, 4 + c, 5 + c, 6 + c}; !cmp.Equal(got, want) {
			t.Errorf("AddArrayF32(%v): got %v but want %v", c, got, want)
		}
	}
}

// TestAddStVecs checks calling a function with structure parameters
// whose field axis length is a generic parameter.
// The function is compiled once and then called with different values.
func TestAddStVecs(t *testing.T) {
	newStVec := generics.Funcs.NewStVec.Spec(3)
	x, err := newStVec(types.ArrayFloat32([]float32{1, 2, 3}))
	if err != nil {
		t.Fatalf("NewStVec(3)([1 2 3]) failed: %+v", err)
	}
	addStVecs := generics.Funcs.AddStVecs.Spec(3)
	for _, c := range []float32{2, -1} {
		y, err := newStVec(types.ArrayFloat32([]float32{c, c, c}))
		if err != nil {
			t.Fatalf("NewStVec(3)([%v %v %v]) failed: %+v", c, c, c, err)
		}
		vec, err := addStVecs(x, y)
		if err != nil {
			t.Errorf("AddStVecs(3)({[1 2 3]}, {[%v %v %v]}) failed: %+v", c, c, c, err)
			continue
		}
		if got, want := gxtesting.FetchArray(t, vec.Val), []float32{1 + c, 2 + c, 3 + c}; !cmp.Equal(got, want) {
			t.Errorf("AddStVecs(%v): got %v but want %v", c, got, want)
		}
	}
}

func setupTest(dev *api.Device) error {
	var err error
	generics, err = generics_go_gx.BuildHandleFor(dev)
	return err
}
