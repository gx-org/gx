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
	"strings"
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

// TestVecF32CannotInfer checks the error when generic arguments are missing.
func TestVecF32CannotInfer(t *testing.T) {
	_, err := generics.Funcs.ZeroVecF32()
	errS := "<no error>"
	if err != nil {
		errS = err.Error()
	}
	want := "cannot infer generic parameter(s) Size of ZeroVecF32 from the arguments"
	if !strings.Contains(errS, want) {
		t.Errorf("invalid error message: got %q but want %q", errS, want)
	}
}

// TestVecF32 checks calling a function with a generic axis length.
func TestVecF32(t *testing.T) {
	zeroVecF32, err := generics.GFuncs.ZeroVecF32.Spec(3)
	if err != nil {
		t.Fatalf("ZeroVecF32.Spec(3) failed: %+v", err)
	}
	vec, err := zeroVecF32()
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

// TestArray2DF32 checks calling a function with two generic axis lengths.
// The specialisation of the first generic parameter is reused for different values of the second one.
func TestArray2DF32(t *testing.T) {
	zeroArray2DF32Rows, err := generics.GFuncs.ZeroArray2DF32.Spec(2)
	if err != nil {
		t.Fatalf("ZeroArray2DF32.Spec(2) failed: %+v", err)
	}
	for _, cols := range []int{3, 4} {
		zeroArray2DF32, err := zeroArray2DF32Rows.Spec(cols)
		if err != nil {
			t.Fatalf("ZeroArray2DF32.Spec(2).Spec(%d) failed: %+v", cols, err)
		}
		array, err := zeroArray2DF32()
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if got, want := array.Shape().Dimensions, []int{2, cols}; !cmp.Equal(got, want) {
			t.Errorf("ZeroArray2DF32(2, %d): got shape %v but want %v", cols, got, want)
		}
		if got, want := gxtesting.FetchArray(t, array), make([]float32, 2*cols); !cmp.Equal(got, want) {
			t.Errorf("ZeroArray2DF32(2, %d): got %v but want %v", cols, got, want)
		}
	}
}

// TestArrayF32 checks calling a function with a generic shape.
func TestArrayF32(t *testing.T) {
	zeroArrayF32, err := generics.GFuncs.ZeroArrayF32.Spec([]int{2, 3})
	if err != nil {
		t.Fatalf("ZeroArrayF32.Spec([2 3]) failed: %+v", err)
	}
	array, err := zeroArrayF32()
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
	cstVecF32, err := generics.GFuncs.CstVecF32.Spec(3)
	if err != nil {
		t.Fatalf("CstVecF32.Spec(3) failed: %+v", err)
	}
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
	cstArrayF32, err := generics.GFuncs.CstArrayF32.Spec([]int{2, 3})
	if err != nil {
		t.Fatalf("CstArrayF32.Spec([2 3]) failed: %+v", err)
	}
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
	addVecF32, err := generics.GFuncs.AddVecF32.Spec(3)
	if err != nil {
		t.Fatalf("AddVecF32.Spec(3) failed: %+v", err)
	}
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
	for _, c := range []float32{2, -1} {
		array, err := generics.Funcs.AddArrayF32(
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

// TestAddArrayF32CacheError checks the error when the cache is invalid.
func TestAddArrayF32CacheError(t *testing.T) {
	x23 := types.ArrayFloat32([]float32{1, 2, 3, 4, 5, 6}, 2, 3)
	_, err := generics.Funcs.AddArrayF32(x23, x23)
	if err != nil {
		t.Fatalf("AddArrayF32(%v, %v) failed: %+v", x23, x23, err)
	}
	x2 := types.ArrayFloat32([]float32{1, 2}, 2)
	_, err = generics.Funcs.AddArrayF32(x2, x2)
	errS := "<no error>"
	if err != nil {
		errS = err.Error()
	}
	want := "cannot use [2]float32 as [2][3]float32 for argument x"
	if !strings.Contains(errS, want) {
		t.Errorf("invalid error message: got %q but want %q", errS, want)
	}
}

// TestAddArrayF32Spec checks calling a function with array parameters
// whose shape is a generic parameter.
// The function is compiled once and then called with different values.
func TestAddArrayF32Spec(t *testing.T) {
	addArrayF32, err := generics.GFuncs.AddArrayF32.Spec([]int{2, 3})
	if err != nil {
		t.Fatalf("AddArrayF32.Spec([2 3]) failed: %+v", err)
	}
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

// TestAddStVecsSpec checks calling a function with structure parameters
// whose field axis length is a generic parameter.
// The function is compiled once and then called with different values.
func TestAddStVecsSpec(t *testing.T) {
	newStVec, err := generics.GFuncs.NewStVec.Spec(3)
	if err != nil {
		t.Fatalf("NewStVec.Spec(3) failed: %+v", err)
	}
	x, err := newStVec(types.ArrayFloat32([]float32{1, 2, 3}))
	if err != nil {
		t.Fatalf("NewStVec(3)([1 2 3]) failed: %+v", err)
	}
	addStVecs, err := generics.GFuncs.AddStVecs.Spec(3)
	if err != nil {
		t.Fatalf("AddStVecs.Spec(3) failed: %+v", err)
	}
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

// TestAddVecF32Infer checks calling a function compiled for the value of its generic parameter
// inferred from the arguments.
func TestAddVecF32Infer(t *testing.T) {
	x := types.ArrayFloat32([]float32{1, 2, 3})
	y := types.ArrayFloat32([]float32{2, 2, 2})
	addVecF32, err := generics.GFuncs.AddVecF32.Infer(x, y)
	if err != nil {
		t.Fatalf("AddVecF32.Infer([1 2 3], [2 2 2]) failed: %+v", err)
	}
	vec, err := addVecF32(x, y)
	if err != nil {
		t.Fatalf("AddVecF32([1 2 3], [2 2 2]) failed: %+v", err)
	}
	if got, want := gxtesting.FetchArray(t, vec), []float32{3, 4, 5}; !cmp.Equal(got, want) {
		t.Errorf("AddVecF32([1 2 3], [2 2 2]): got %v but want %v", got, want)
	}
}

// TestIdentityArray2DF32Infer checks calling a function compiled for the value of its first
// generic parameter set by Spec and the value of its second one inferred from the arguments.
func TestIdentityArray2DF32Infer(t *testing.T) {
	identityRows, err := generics.GFuncs.IdentityArray2DF32.Spec(2)
	if err != nil {
		t.Fatalf("IdentityArray2DF32.Spec(2) failed: %+v", err)
	}
	x := types.ArrayFloat32([]float32{1, 2, 3, 4, 5, 6}, 2, 3)
	identity, err := identityRows.Infer(x)
	if err != nil {
		t.Fatalf("IdentityArray2DF32.Spec(2).Infer([[1 2 3] [4 5 6]]) failed: %+v", err)
	}
	array, err := identity(x)
	if err != nil {
		t.Fatalf("IdentityArray2DF32([[1 2 3] [4 5 6]]) failed: %+v", err)
	}
	if got, want := array.Shape().Dimensions, []int{2, 3}; !cmp.Equal(got, want) {
		t.Errorf("IdentityArray2DF32([[1 2 3] [4 5 6]]): got shape %v but want %v", got, want)
	}
	if got, want := gxtesting.FetchArray(t, array), []float32{1, 2, 3, 4, 5, 6}; !cmp.Equal(got, want) {
		t.Errorf("IdentityArray2DF32([[1 2 3] [4 5 6]]): got %v but want %v", got, want)
	}
}

// TestIdentityArray2DF32InferMismatch checks that the generic parameters cannot be inferred
// from arguments not matching the value of a generic parameter already set by Spec.
func TestIdentityArray2DF32InferMismatch(t *testing.T) {
	identityRows, err := generics.GFuncs.IdentityArray2DF32.Spec(4)
	if err != nil {
		t.Fatalf("IdentityArray2DF32.Spec(4) failed: %+v", err)
	}
	x := types.ArrayFloat32([]float32{1, 2, 3, 4, 5, 6}, 2, 3)
	_, err = identityRows.Infer(x)
	if want := "cannot use [2][3]float32 as [4][3]float32 for argument x"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("IdentityArray2DF32.Spec(4).Infer([[1 2 3] [4 5 6]]) returned error %v, want an error containing %q", err, want)
	}
}

// TestAddVecF32InferRankMismatch checks that the generic parameters cannot be inferred
// from arguments with more axes than the parameters.
// The inference succeeds because it defines Size from the first axis of the arguments
// and ignores their other axes: the arguments are then rejected when checked against
// the parameter types specialised with the inferred value.
func TestAddVecF32InferRankMismatch(t *testing.T) {
	x := types.ArrayFloat32([]float32{1, 2, 3, 4, 5, 6}, 2, 3)
	_, err := generics.GFuncs.AddVecF32.Infer(x, x)
	if want := "in call to AddVecF32: cannot use [2][3]float32 as [2]float32 for argument x"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("AddVecF32.Infer([[1 2 3] [4 5 6]], [[1 2 3] [4 5 6]]) returned error %v, want an error containing %q", err, want)
	}
}

// TestAddVecF32Funcs checks calling a generic function from Funcs.
// The function is compiled for the value of its generic parameter inferred from the arguments
// of the first call. The compiled function is then reused by the next call.
func TestAddVecF32Funcs(t *testing.T) {
	x := types.ArrayFloat32([]float32{1, 2, 3})
	for _, c := range []float32{2, -1} {
		vec, err := generics.Funcs.AddVecF32(x, types.ArrayFloat32([]float32{c, c, c}))
		if err != nil {
			t.Fatalf("AddVecF32([1 2 3], [%v %v %v]) failed: %+v", c, c, c, err)
		}
		if got, want := gxtesting.FetchArray(t, vec), []float32{1 + c, 2 + c, 3 + c}; !cmp.Equal(got, want) {
			t.Errorf("AddVecF32([1 2 3], [%v %v %v]): got %v but want %v", c, c, c, got, want)
		}
	}
}

// TestAddPair checks calling a function with a generic parameter of a structure type.
func TestAddPair(t *testing.T) {
	pair := generics.Types.NewPair()
	pair.A = types.Int(1)
	pair.B = types.Int(2)
	addPair, err := generics.GFuncs.AddPair.Spec(pair)
	if err != nil {
		t.Fatalf("AddPair.Spec({1 2}) failed: %+v", err)
	}
	sum, err := addPair()
	if err != nil {
		t.Fatalf("AddPair({1 2})() failed: %+v", err)
	}
	if got, want := gxtesting.FetchAtom(t, sum), 3; got != want {
		t.Errorf("AddPair({1 2})(): got %v but want %v", got, want)
	}
}

func setupTest(dev *api.Device) error {
	var err error
	generics, err = generics_go_gx.BuildHandleFor(dev)
	return err
}
