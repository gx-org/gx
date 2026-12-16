
// Copyright 2024 Google LLC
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

// Package main generates a main function to run all the GX tests of a file.
// Automatically generated from google3/third_party/gxlang/gx/golang/tools/testsmain.go.
//
// DO NOT EDIT
package genericstest

import (
	"testing"
	"github.com/gx-org/gx/api"
)

var tests = []struct{
  name string
  test func(*testing.T)
}{
	{name: "TestNewUseS", test: TestNewUseS},
	{name: "TestNewUseGenTag", test: TestNewUseGenTag},
	{name: "TestTakeConcreteArray", test: TestTakeConcreteArray},
	{name: "TestVecF32CannotInfer", test: TestVecF32CannotInfer},
	{name: "TestVecF32", test: TestVecF32},
	{name: "TestArray2DF32", test: TestArray2DF32},
	{name: "TestArrayF32", test: TestArrayF32},
	{name: "TestCstVecF32", test: TestCstVecF32},
	{name: "TestCstArrayF32", test: TestCstArrayF32},
	{name: "TestAddVecF32", test: TestAddVecF32},
	{name: "TestAddArrayF32", test: TestAddArrayF32},
	{name: "TestAddArrayF32CacheError", test: TestAddArrayF32CacheError},
	{name: "TestAddArrayF32Spec", test: TestAddArrayF32Spec},
	{name: "TestAddStVecsSpec", test: TestAddStVecsSpec},
	{name: "TestAddVecF32Infer", test: TestAddVecF32Infer},
	{name: "TestIdentityArray2DF32Infer", test: TestIdentityArray2DF32Infer},
	{name: "TestIdentityArray2DF32InferMismatch", test: TestIdentityArray2DF32InferMismatch},
	{name: "TestAddVecF32InferRankMismatch", test: TestAddVecF32InferRankMismatch},
	{name: "TestAddVecF32Funcs", test: TestAddVecF32Funcs},
	{name: "TestAddPair", test: TestAddPair},

}

func Run(t *testing.T, dev *api.Device) {
	t.Helper()
	err := setupTest(dev)
	if err != nil {
		t.Errorf("cannot run genericstest tests: %+v", err)
		return
	}
	for _, test := range tests {
		t.Run("genericstest."+test.name, test.test)
	}
}

