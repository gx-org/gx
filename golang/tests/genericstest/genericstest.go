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
	"github.com/gx-org/gx/tests/bindings/generics/generics_go_gx"
	gxtesting "github.com/gx-org/gx/tests/testing"
)

var generics *generics_go_gx.PackageHandle

// TestNewUseS checks that UseS is exported even if its private field uses a generic type.
func TestNewUseS(t *testing.T) {
	generics.Factory.NewUseS()
}

// TestVecF32 checks calling a function with a generic axis length.
func TestVecF32(t *testing.T) {
	vec, err := generics.GFuncs.VecF32(3)()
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
	array, err := generics.GFuncs.ArrayF32([]int{2, 3})()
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

func setupTest(dev *api.Device) error {
	var err error
	generics, err = generics_go_gx.BuildHandleFor(dev)
	return err
}
