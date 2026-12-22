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

// Package gocgx_test tests CGX. Tests are not in this file because Go tests do not support CGo.
package gocgx_test

import (
	"testing"

	"github.com/gx-org/gx/golang/binder/cgx/tests/gocgx"
)

func TestGenericScalar(t *testing.T) {
	gocgx.TestGenericScalar(t)
}

func TestGenericSlice(t *testing.T) {
	gocgx.TestGenericSlice(t)
}

func TestFunctionSpec(t *testing.T) {
	gocgx.TestFunctionSpec(t)
}

func TestFunctionSpecMultipleArgs(t *testing.T) {
	gocgx.TestFunctionSpecMultipleArgs(t)
}

func TestFunctionSpecParams(t *testing.T) {
	gocgx.TestFunctionSpecParams(t)
}

func TestFunctionInfer(t *testing.T) {
	gocgx.TestFunctionInfer(t)
}

func TestGenericStructMethods(t *testing.T) {
	gocgx.TestGenericStructMethods(t)
}

func TestValueHostBufferToHostError(t *testing.T) {
	gocgx.TestValueHostBufferToHostError(t)
}

func TestValueGetFetchError(t *testing.T) {
	gocgx.TestValueGetFetchError(t)
}

func TestValueSliceElements(t *testing.T) {
	gocgx.TestValueSliceElements(t)
}

func TestInvalidHandlePanic(t *testing.T) {
	gocgx.TestInvalidHandlePanic(t)
}

func TestValueShapeAfterFinalize(t *testing.T) {
	gocgx.TestValueShapeAfterFinalize(t)
}
