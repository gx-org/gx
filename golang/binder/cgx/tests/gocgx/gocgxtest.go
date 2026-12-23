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

package gocgx

// #include <golang/binder/cgx/cgx.h>
// #include <golang/binder/cgx/cgx.cgo.h>
import "C"

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/cgx/handle"
	cgxtesting "github.com/gx-org/gx/golang/binder/cgx/testing"
	"github.com/gx-org/gx/interp/elements"

	// Required for the C headers.
	_ "github.com/gx-org/gx/golang/binder/cgx"
)

const genericsPackage = "github.com/gx-org/gx/tests/bindings/generics"

// TestGenericScalar tests calling a generic GX function.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestGenericScalar(t *testing.T) {
	const size = 3
	const want = "DeviceArray{DeviceID: 0}: [3]float32{0, 0, 0}"

	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	// Create the argument value.
	vecSize := C.cgx_value_new_int64(C.cgx_device(dev), size)
	if vecSize.error != Null {
		t.Fatal(GoError(Error(vecSize.error)))
		return
	}
	defer C.cgx_release_reference(vecSize.value)

	fn, err := FindFunction(genpkg, "ZeroVecF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	// Run the function.
	vals, err := RunFunc(fn, Value(vecSize.value))
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(vals)

	// Compare the result.
	got := String(vals[0])
	if got != want {
		t.Errorf("got %s but want %s", got, want)
	}
}

// TestGenericSlice tests calling a generic GX function.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestGenericSlice(t *testing.T) {
	const want = `DeviceArray{DeviceID: 0}: [2][3]float32{
	{0, 0, 0},
	{0, 0, 0},
}`

	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	// Create the argument value.
	arraySize, err := Send(dev, C.CGX_INT64, []int64{2, 3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(arraySize))

	fn, err := FindFunction(genpkg, "ZeroArrayF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	// Run the function.
	vals, err := RunFunc(fn, arraySize)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(vals)

	// Compare the result.
	got := String(vals[0])
	if got != want {
		t.Errorf("got %s but want %s", got, want)
	}
}

// TestFunctionSpec tests specialising a generic GX function with cgx_function_spec
// and running the specialised function given the values of its parameters only.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestFunctionSpec(t *testing.T) {
	const want = "DeviceArray{DeviceID: 0}: [3]float32{2, 2, 2}"
	const wantSpecErr = "all their values have already been set"

	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	fn, err := FindFunction(genpkg, "CstVecF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	// Specialise the function with the value of its generic parameter.
	vecSize := C.cgx_value_new_int64(C.cgx_device(dev), 3)
	if vecSize.error != Null {
		t.Fatal(GoError(Error(vecSize.error)))
	}
	defer C.cgx_release_reference(vecSize.value)
	specFn, err := SpecFunc(fn, Value(vecSize.value))
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(specFn))

	// The value of the only generic parameter has been set: the function cannot be specialised further.
	if _, err := SpecFunc(specFn, Value(vecSize.value)); err == nil || !strings.Contains(err.Error(), wantSpecErr) {
		t.Errorf("SpecFunc(CstVecF32[3], 3) returned error %v, want an error containing %q", err, wantSpecErr)
	}

	// Run the specialised function given the value of its parameter only.
	cst := C.cgx_value_new_float32(C.cgx_device(dev), 2)
	if cst.error != Null {
		t.Fatal(GoError(Error(cst.error)))
	}
	defer C.cgx_release_reference(cst.value)
	vals, err := RunFunc(specFn, Value(cst.value))
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(vals)

	// Compare the result.
	if got := String(vals[0]); got != want {
		t.Errorf("got %s but want %s", got, want)
	}
}

// TestFunctionSpecMultipleArgs tests specialising a generic GX function with the values of
// several generic parameters at once with cgx_function_spec.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestFunctionSpecMultipleArgs(t *testing.T) {
	const want = `DeviceArray{DeviceID: 0}: [2][3]float32{
	{1, 2, 3},
	{4, 5, 6},
}`

	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	// func IdentityArray2DF32[Rows, Cols int](x [Rows][Cols]float32) [Rows][Cols]float32
	fn, err := FindFunction(genpkg, "IdentityArray2DF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	// Specialise the function with the values of both of its generic parameters, in order.
	rows := C.cgx_value_new_int64(C.cgx_device(dev), 2)
	if rows.error != Null {
		t.Fatal(GoError(Error(rows.error)))
	}
	defer C.cgx_release_reference(rows.value)
	cols := C.cgx_value_new_int64(C.cgx_device(dev), 3)
	if cols.error != Null {
		t.Fatal(GoError(Error(cols.error)))
	}
	defer C.cgx_release_reference(cols.value)
	specFn, err := SpecFunc(fn, Value(rows.value), Value(cols.value))
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(specFn))

	// Run the specialised function given the value of its parameter only.
	x, err := Send(dev, C.CGX_FLOAT32, []float32{1, 2, 3, 4, 5, 6}, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(x))
	vals, err := RunFunc(specFn, x)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(vals)

	// Compare the result.
	if got := String(vals[0]); got != want {
		t.Errorf("got %s but want %s", got, want)
	}
}

// TestFunctionSpecParams tests that cgx_function_num_params, cgx_function_param_dtype, and
// cgx_function_signature describe a generic GX function specialised with cgx_function_spec.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestFunctionSpecParams(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	// func IdentityArray2DF32[Rows, Cols int](x [Rows][Cols]float32) [Rows][Cols]float32
	fn, err := FindFunction(genpkg, "IdentityArray2DF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	// Specialise the function with the values of its generic parameters, one at a time.
	rows := C.cgx_value_new_int64(C.cgx_device(dev), 2)
	if rows.error != Null {
		t.Fatal(GoError(Error(rows.error)))
	}
	defer C.cgx_release_reference(rows.value)
	fnRows, err := SpecFunc(fn, Value(rows.value))
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fnRows))
	cols := C.cgx_value_new_int64(C.cgx_device(dev), 3)
	if cols.error != Null {
		t.Fatal(GoError(Error(cols.error)))
	}
	defer C.cgx_release_reference(cols.value)
	fnRowsCols, err := SpecFunc(fnRows, Value(cols.value))
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fnRowsCols))

	for _, tc := range []struct {
		desc string
		fn   Function
		// wantDTypes are the data types of the values passed to cgx_function_run.
		wantDTypes []C.enum_cgx_value_kind
	}{
		{
			desc:       "IdentityArray2DF32",
			fn:         fn,
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_INT, C.CGX_INT, C.CGX_FLOAT32},
		},
		{
			desc:       "IdentityArray2DF32[2]",
			fn:         fnRows,
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_INT, C.CGX_FLOAT32},
		},
		{
			desc:       "IdentityArray2DF32[2, 3]",
			fn:         fnRowsCols,
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_FLOAT32},
		},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			cfn := C.cgx_function(tc.fn)
			if got, want := int(C.cgx_function_num_params(cfn)), len(tc.wantDTypes); got != want {
				t.Errorf("cgx_function_num_params() = %d, want %d", got, want)
			}
			for i, want := range tc.wantDTypes {
				if got := C.cgx_function_param_dtype(cfn, C.GoInt(i)); got != want {
					t.Errorf("cgx_function_param_dtype(%d) = %d, want %d", i, got, want)
				}
			}
			outOfRange := len(tc.wantDTypes)
			if got, want := C.cgx_function_param_dtype(cfn, C.GoInt(outOfRange)), C.enum_cgx_value_kind(C.CGX_INVALID); got != want {
				t.Errorf("cgx_function_param_dtype(%d) = %d, want %d", outOfRange, got, want)
			}

			sig := C.cgx_function_signature(cfn)
			if sig.error != Null {
				defer C.cgx_release_reference(C.cgx_handle(sig.error))
				t.Fatalf("cgx_function_signature() failed: %v", GoError(Error(sig.error)))
			}
			defer C.cgx_free_function_signature_result(&sig)
			params := unsafe.Slice(sig.parameter, sig.parameter_size)
			if len(params) != 1 {
				t.Fatalf("cgx_function_signature() returned %d parameters, want 1", len(params))
			}
			if got, want := C.GoString(params[0].name), "x"; got != want {
				t.Errorf("cgx_function_signature() parameter name = %q, want %q", got, want)
			}
			if got, want := params[0].kind, C.enum_cgx_value_kind(C.CGX_ARRAY); got != want {
				t.Errorf("cgx_function_signature() parameter kind = %d, want %d", got, want)
			}
			if got, want := int(sig.result_size), 1; got != want {
				t.Errorf("cgx_function_signature() returned %d results, want %d", got, want)
			}
		})
	}
}

// TestFunctionInfer tests specialising a generic GX function with the values of its generic
// parameters inferred from its arguments by cgx_function_infer.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestFunctionInfer(t *testing.T) {
	const want = "DeviceArray{DeviceID: 0}: [3]float32{3, 4, 5}"

	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	// Build the package.
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	// func AddVecF32[Size int](x, y [Size]float32) [Size]float32
	fn, err := FindFunction(genpkg, "AddVecF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(fn))

	x, err := Send(dev, C.CGX_FLOAT32, []float32{1, 2, 3}, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(x))
	y, err := Send(dev, C.CGX_FLOAT32, []float32{2, 2, 2}, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(y))

	// Infer Size from the arguments.
	inferred, err := InferFunc(fn, x, y)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(inferred))
	if got, want := int(C.cgx_function_num_params(C.cgx_function(inferred))), 2; got != want {
		t.Errorf("cgx_function_num_params() = %d, want %d", got, want)
	}

	// Run the function given the values of its parameters only.
	vals, err := RunFunc(inferred, x, y)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(vals)

	// Compare the result.
	if got := String(vals[0]); got != want {
		t.Errorf("got %s but want %s", got, want)
	}
}

// TestGenericStructMethods verifies method lookup, listing, and receiver parameter filtering on
// generic structures via the CGX API.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestGenericStructMethods(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()
	genpkg, err := BuildPackage(rtm, dev, genericsPackage)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(genpkg))

	checkCError := func(cErr C.cgx_error, operation string) {
		t.Helper()
		if cErr != Null {
			defer C.cgx_release_reference(C.cgx_handle(cErr))
			t.Fatalf("%s failed: %v", operation, GoError(Error(cErr)))
		}
	}
	checkMethodParams := func(fn C.cgx_function, wantDTypes ...C.enum_cgx_value_kind) {
		t.Helper()
		if got, want := int(C.cgx_function_num_params(fn)), len(wantDTypes); got != want {
			t.Errorf("cgx_function_num_params() = %d, want %d", got, want)
		}
		for i, want := range wantDTypes {
			if got := C.cgx_function_param_dtype(fn, C.GoInt(i)); got != want {
				t.Errorf("cgx_function_param_dtype(%d) = %d, want %d", i, got, want)
			}
		}
	}
	findMethod := func(typ C.cgx_type, name string) C.cgx_function {
		t.Helper()
		cName := C.CString(name)
		defer C.free(unsafe.Pointer(cName))
		res := C.cgx_type_method_find(typ, cName)
		checkCError(res.error, "cgx_type_method_find")
		return res.function
	}
	functionName := func(fn C.cgx_function) string {
		cName := C.cgx_function_name(fn)
		defer C.free(unsafe.Pointer(cName))
		return C.GoString(cName)
	}
	callMethod := func(fn C.cgx_function, recv C.cgx_value, args ...C.cgx_value) C.struct_cgx_function_run_result {
		var cArgs *C.cgx_value
		if len(args) > 0 {
			pinner := runtime.Pinner{}
			pinner.Pin(unsafe.SliceData(args))
			defer pinner.Unpin()
			cArgs = unsafe.SliceData(args)
		}
		return C.cgx_function_run(fn, recv, C.int(len(args)), cArgs)
	}
	runMethodWant := func(fn C.cgx_function, recv C.cgx_value, want string, args ...C.cgx_value) {
		t.Helper()
		res := callMethod(fn, recv, args...)
		checkCError(res.error, "cgx_function_run")
		defer C.cgx_free_function_run_result(&res)
		defer C.cgx_release_references(res.values, res.value_size)
		values := unsafe.Slice(res.values, res.value_size)
		if got := String(Value(values[0])); got != want {
			t.Errorf("cgx_function_run() = %s, want %s", got, want)
		}
	}
	runMethodErr := func(fn C.cgx_function, recv C.cgx_value, wantSubstr string, args ...C.cgx_value) {
		t.Helper()
		res := callMethod(fn, recv, args...)
		if res.value_size > 0 {
			defer C.cgx_free_function_run_result(&res)
			defer C.cgx_release_references(res.values, res.value_size)
		}
		if res.error == Null {
			t.Fatalf("cgx_function_run() succeeded, want error containing %q", wantSubstr)
		}
		defer C.cgx_release_reference(C.cgx_handle(res.error))
		if got := GoError(Error(res.error)).Error(); !strings.Contains(got, wantSubstr) {
			t.Errorf("cgx_function_run() error = %q, want substring %q", got, wantSubstr)
		}
	}
	checkTypeMethods := func(typ C.cgx_type, want map[string][]C.enum_cgx_value_kind) {
		t.Helper()
		listResult := C.cgx_type_list_methods(typ)
		checkCError(listResult.error, "cgx_type_list_methods")
		defer C.cgx_free_list_functions_result(&listResult)
		methods := unsafe.Slice(listResult.funcs, listResult.num_functions)
		for _, fn := range methods {
			defer C.cgx_release_reference(C.cgx_handle(fn))
		}
		if len(methods) != len(want) {
			t.Fatalf("cgx_type_list_methods() returned %d methods, want %d", len(methods), len(want))
		}
		byName := make(map[string]C.cgx_function, len(methods))
		for _, fn := range methods {
			byName[functionName(fn)] = fn
		}
		for name, wantDTypes := range want {
			fn, ok := byName[name]
			if !ok {
				t.Fatalf("cgx_type_list_methods() missing method %q", name)
			}
			checkMethodParams(fn, wantDTypes...)
		}
	}

	// Specialised VecPair[float32, 2] resolves parameter dtype from receiver arguments.
	newPair, err := FindFunction(genpkg, "NewVecPairF32")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(newPair))
	pairValues, err := RunFunc(newPair)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(pairValues)
	pairType := C.cgx_value_get_type(C.cgx_package(genpkg), C.cgx_value(pairValues[0]))
	defer C.cgx_release_reference(C.cgx_handle(pairType))
	checkTypeMethods(pairType, map[string][]C.enum_cgx_value_kind{
		"Add": {C.CGX_FLOAT32},
	})

	pairAdd := findMethod(pairType, "Add")
	defer C.cgx_release_reference(C.cgx_handle(pairAdd))
	checkMethodParams(pairAdd, C.CGX_FLOAT32)
	xVector, err := Send(dev, C.CGX_FLOAT32, []float32{10, 20}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(xVector))
	runMethodWant(pairAdd, C.cgx_value(pairValues[0]), "DeviceArray{DeviceID: 0}: [2]float32{14, 26}", C.cgx_value(xVector))

	// Specialised StVec[3] binds receiver Size=3 while keeping method-level generic parameter N.
	newStVec, err := FindFunction(genpkg, "NewStVec")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(newStVec))
	size3 := C.cgx_value_new_int64(C.cgx_device(dev), 3)
	checkCError(size3.error, "cgx_value_new_int64(3)")
	defer C.cgx_release_reference(size3.value)
	initStVec, err := Send(dev, C.CGX_FLOAT32, []float32{1, 2, 3}, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(initStVec))
	stVecValues, err := RunFunc(newStVec, Value(size3.value), initStVec)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(stVecValues)
	stVecType := C.cgx_value_get_type(C.cgx_package(genpkg), C.cgx_value(stVecValues[0]))
	defer C.cgx_release_reference(C.cgx_handle(stVecType))
	checkTypeMethods(stVecType, map[string][]C.enum_cgx_value_kind{
		"Scaled":       {C.CGX_FLOAT32},
		"ScaleByFirst": {C.CGX_INT, C.CGX_FLOAT32},
	})

	stVecScaleByFirst := findMethod(stVecType, "ScaleByFirst")
	defer C.cgx_release_reference(C.cgx_handle(stVecScaleByFirst))
	checkMethodParams(stVecScaleByFirst, C.CGX_INT, C.CGX_FLOAT32)

	twoVal := C.cgx_value_new_int64(C.cgx_device(dev), 2)
	checkCError(twoVal.error, "cgx_value_new_int64(2)")
	defer C.cgx_release_reference(twoVal.value)
	scaleVec, err := Send(dev, C.CGX_FLOAT32, []float32{3, 9}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(scaleVec))

	specScaleByFirst, err := SpecFunc(Function(stVecScaleByFirst), Value(twoVal.value))
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(specScaleByFirst))
	checkMethodParams(C.cgx_function(specScaleByFirst), C.CGX_FLOAT32)
	runMethodWant(C.cgx_function(specScaleByFirst), C.cgx_value(stVecValues[0]), "DeviceArray{DeviceID: 0}: [3]float32{3, 6, 9}", C.cgx_value(scaleVec))

	inferredScaleByFirst, err := InferFunc(Function(stVecScaleByFirst), scaleVec)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(inferredScaleByFirst))
	checkMethodParams(C.cgx_function(inferredScaleByFirst), C.CGX_FLOAT32)
	runMethodWant(C.cgx_function(inferredScaleByFirst), C.cgx_value(stVecValues[0]), "DeviceArray{DeviceID: 0}: [3]float32{3, 6, 9}", C.cgx_value(scaleVec))

	// Specialised Box[[]int{2, 3}] binds slice shape parameter Shape across all methods.
	newBox, err := FindFunction(genpkg, "NewBox")
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(newBox))
	boxShape, err := Send(dev, C.CGX_INT64, []int64{2, 3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(boxShape))
	boxInit, err := Send(dev, C.CGX_FLOAT32, []float32{1, 2, 3, 4, 5, 6}, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(boxInit))
	boxValues, err := RunFunc(newBox, boxShape, boxInit)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseValues(boxValues)
	boxType := C.cgx_value_get_type(C.cgx_package(genpkg), C.cgx_value(boxValues[0]))
	defer C.cgx_release_reference(C.cgx_handle(boxType))
	checkTypeMethods(boxType, map[string][]C.enum_cgx_value_kind{
		"Scaled": {C.CGX_FLOAT32},
		"Add":    {C.CGX_INVALID},
		"Double": {},
		"Zero":   {},
		"Shift":  {C.CGX_FLOAT32},
		"Fill":   {C.CGX_INT, C.CGX_FLOAT32},
		"Eval":   {C.CGX_INT, C.CGX_INT, C.CGX_INT, C.CGX_FLOAT32, C.CGX_INT32},
	})
	scalarTwo := C.cgx_value_new_float32(C.cgx_device(dev), 2)
	checkCError(scalarTwo.error, "cgx_value_new_float32(2)")
	defer C.cgx_release_reference(scalarTwo.value)
	boxScaled := findMethod(boxType, "Scaled")
	defer C.cgx_release_reference(C.cgx_handle(boxScaled))
	runMethodWant(boxScaled, C.cgx_value(boxValues[0]), "DeviceArray{DeviceID: 0}: [2][3]float32{\n\t{2, 4, 6},\n\t{8, 10, 12},\n}", scalarTwo.value)
	boxDouble := findMethod(boxType, "Double")
	defer C.cgx_release_reference(C.cgx_handle(boxDouble))
	runMethodWant(boxDouble, C.cgx_value(boxValues[0]), "generics.Box[[]int{2, 3}]{\n\tData: DeviceArray{DeviceID: 0}: [2][3]float32{\n\t\t{2, 4, 6},\n\t\t{8, 10, 12},\n\t},\n}")
	boxShift := findMethod(boxType, "Shift")
	defer C.cgx_release_reference(C.cgx_handle(boxShift))
	runMethodWant(boxShift, C.cgx_value(boxValues[0]), "generics.Box[[]int{2, 3}]{\n\tData: DeviceArray{DeviceID: 0}: [2][3]float32{\n\t\t{3, 4, 5},\n\t\t{6, 7, 8},\n\t},\n}", scalarTwo.value)
	boxAdd := findMethod(boxType, "Add")
	defer C.cgx_release_reference(C.cgx_handle(boxAdd))
	runMethodWant(boxAdd, C.cgx_value(boxValues[0]), "generics.Box[[]int{2, 3}]{\n\tData: DeviceArray{DeviceID: 0}: [2][3]float32{\n\t\t{2, 4, 6},\n\t\t{8, 10, 12},\n\t},\n}", C.cgx_value(boxValues[0]))
	boxZero := findMethod(boxType, "Zero")
	defer C.cgx_release_reference(C.cgx_handle(boxZero))
	runMethodWant(boxZero, C.cgx_value(boxValues[0]), "generics.Box[[]int{2, 3}]{\n\tData: DeviceArray{DeviceID: 0}: [2][3]float32{\n\t\t{0, 0, 0},\n\t\t{0, 0, 0},\n\t},\n}")

	// Unspecialised package types exclude receiver type parameters and keep method generic ones,
	// and reject calling, specialising, or inferring methods before the receiver type is specialised.
	findPackageType := func(name string) C.cgx_type {
		t.Helper()
		cTypeName := C.CString(name)
		defer C.free(unsafe.Pointer(cTypeName))
		typeResult := C.cgx_type_find(C.cgx_package(genpkg), cTypeName)
		checkCError(typeResult.error, "cgx_type_find")
		return typeResult.iface
	}
	const wantUnspecErr = "unspecialised type"
	for _, testCase := range []struct {
		typeName   string
		methodName string
		wantDTypes []C.enum_cgx_value_kind
		specArg    Value
		inferArg   Value
		recv       C.cgx_value
		runArgs    []C.cgx_value
	}{
		{
			typeName:   "StVec",
			methodName: "Scaled",
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_FLOAT32},
			specArg:    Value(twoVal.value),
			inferArg:   scaleVec,
			recv:       C.cgx_value(stVecValues[0]),
			runArgs:    []C.cgx_value{C.cgx_value(scaleVec)},
		},
		{
			typeName:   "StVec",
			methodName: "ScaleByFirst",
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_INT, C.CGX_FLOAT32},
			specArg:    Value(twoVal.value),
			inferArg:   scaleVec,
			recv:       C.cgx_value(stVecValues[0]),
			runArgs:    []C.cgx_value{twoVal.value, C.cgx_value(scaleVec)},
		},
		{
			typeName:   "VecPair",
			methodName: "Add",
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_INTERFACE},
			specArg:    Value(twoVal.value),
			inferArg:   xVector,
			recv:       C.cgx_value(pairValues[0]),
			runArgs:    []C.cgx_value{C.cgx_value(xVector)},
		},
		{
			typeName:   "Box",
			methodName: "Scaled",
			wantDTypes: []C.enum_cgx_value_kind{C.CGX_FLOAT32},
			specArg:    boxShape,
			inferArg:   Value(scalarTwo.value),
			recv:       C.cgx_value(boxValues[0]),
			runArgs:    []C.cgx_value{scalarTwo.value},
		},
	} {
		pkgType := findPackageType(testCase.typeName)
		defer C.cgx_release_reference(C.cgx_handle(pkgType))
		method := findMethod(pkgType, testCase.methodName)
		defer C.cgx_release_reference(C.cgx_handle(method))
		checkMethodParams(method, testCase.wantDTypes...)

		if specFn, err := SpecFunc(Function(method), testCase.specArg); err == nil || !strings.Contains(err.Error(), wantUnspecErr) {
			if specFn != Null {
				C.cgx_release_reference(C.cgx_handle(specFn))
			}
			t.Errorf("SpecFunc(%s.%s) error = %v, want error containing %q", testCase.typeName, testCase.methodName, err, wantUnspecErr)
		}

		if inferFn, err := InferFunc(Function(method), testCase.inferArg); err == nil || !strings.Contains(err.Error(), wantUnspecErr) {
			if inferFn != Null {
				C.cgx_release_reference(C.cgx_handle(inferFn))
			}
			t.Errorf("InferFunc(%s.%s) error = %v, want error containing %q", testCase.typeName, testCase.methodName, err, wantUnspecErr)
		}

		runMethodErr(method, testCase.recv, wantUnspecErr, testCase.runArgs...)
	}
}

// TestValueHostBufferToHostError tests that cgx_value_host_buffer returns a contextualized error
// when DeviceArray.ToHostArray fails.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestValueHostBufferToHostError(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	_, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	val := C.cgx_value_new_int64(C.cgx_device(dev), 42)
	if val.error != Null {
		t.Fatal(GoError(Error(val.error)))
	}
	defer C.cgx_release_reference(val.value)

	valGo, err := handle.Unwrap[hostio.Value](handle.Handle(val.value))
	if err != nil {
		t.Fatalf("Unwrap() unexpected error: %v", err)
	}
	if err := elements.Finalize(valGo); err != nil {
		t.Fatalf("Finalize() unexpected error: %v", err)
	}

	res := C.cgx_value_host_buffer(val.value)
	if res.buffer != Null {
		C.cgx_release_reference(C.cgx_handle(res.buffer))
		t.Fatalf("cgx_value_host_buffer(%v) buffer = %v, want %v", val.value, res.buffer, Null)
	}
	if res.error == Null {
		t.Fatalf("cgx_value_host_buffer(%v) error = %v, want non-zero handle", val.value, Null)
	}
	defer C.cgx_release_reference(C.cgx_handle(res.error))

	got := GoError(Error(res.error)).Error()
	wantSubstrings := []string{
		fmt.Sprintf("cgx_value_host_buffer: value of handle %d (type int64):", val.value),
		"finalized",
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(got, want) {
			t.Errorf("cgx_value_host_buffer(%v) error = %q, want substring %q", val.value, got, want)
		}
	}
}

type failingTransferBuffer struct {
	compute.Buffer
	shapeErr    error
	transferErr error
}

func (b *failingTransferBuffer) Shape() (shapes.Shape, error) {
	if b.shapeErr != nil {
		return shapes.Shape{}, b.shapeErr
	}
	return b.Buffer.Shape()
}

func (b *failingTransferBuffer) ToFlatData(any) error {
	return b.transferErr
}

// TestValueGetFetchError tests that calling a scalar getter returns a contextualized error when
// querying the shape or fetching the value from the device fails.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestValueGetFetchError(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	_, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	val := C.cgx_value_new_int64(C.cgx_device(dev), 42)
	if val.error != Null {
		t.Fatal(GoError(Error(val.error)))
	}
	defer C.cgx_release_reference(val.value)

	valGo, err := handle.Unwrap[hostio.Value](handle.Handle(val.value))
	if err != nil {
		t.Fatalf("Unwrap() unexpected error: %v", err)
	}
	orig := valGo.(*hostio.DeviceArray)
	failingBuf := &failingTransferBuffer{Buffer: orig.Buffer()}
	failingArray, err := hostio.NewDeviceArray(orig.Type(), failingBuf)
	if err != nil {
		t.Fatalf("NewDeviceArray() unexpected error: %v", err)
	}
	failingHandle := C.cgx_value(handle.Wrap[hostio.Value](failingArray))
	defer C.cgx_release_reference(failingHandle)

	wantShapeErr := errors.New("device shape failed")
	failingBuf.shapeErr = wantShapeErr
	shapeRes := C.cgx_value_get_int64(failingHandle)
	if shapeRes.value != 0 {
		t.Errorf("cgx_value_get_int64(%v) value = %v, want 0", failingHandle, shapeRes.value)
	}
	if shapeRes.error == Null {
		t.Fatalf("cgx_value_get_int64(%v) error = %v, want non-zero handle", failingHandle, Null)
	}
	defer C.cgx_release_reference(C.cgx_handle(shapeRes.error))
	if got, want := GoError(Error(shapeRes.error)).Error(), fmt.Sprintf("cgx_value_get_int64: value of handle %d (type int64): %s", failingHandle, wantShapeErr); !strings.Contains(got, want) {
		t.Errorf("cgx_value_get_int64(%v) error = %q, want substring %q", failingHandle, got, want)
	}

	failingBuf.shapeErr = nil
	wantTransferErr := errors.New("device transfer failed")
	failingBuf.transferErr = wantTransferErr
	res := C.cgx_value_get_int64(failingHandle)
	if res.value != 0 {
		t.Errorf("cgx_value_get_int64(%v) value = %v, want 0", failingHandle, res.value)
	}
	if res.error == Null {
		t.Fatalf("cgx_value_get_int64(%v) error = %v, want non-zero handle", failingHandle, Null)
	}
	defer C.cgx_release_reference(C.cgx_handle(res.error))

	got := GoError(Error(res.error)).Error()
	want := fmt.Sprintf("cgx_value_get_int64: value of handle %d (type int64): %s", failingHandle, wantTransferErr)
	if !strings.Contains(got, want) {
		t.Errorf("cgx_value_get_int64(%v) error = %q, want substring %q", failingHandle, got, want)
	}
}

type nonValueElement struct{}

func (nonValueElement) Type() ir.Type { return ir.IntType() }

// TestValueSliceElements tests cgx_value_slice_elements for empty, plain, named, and invalid inputs.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestValueSliceElements(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	_, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	newInt64 := func(v int64) (C.cgx_value, hostio.Value) {
		t.Helper()
		res := C.cgx_value_new_int64(C.cgx_device(dev), C.int64_t(v))
		if res.error != Null {
			t.Fatal(GoError(Error(res.error)))
		}
		el, err := handle.Unwrap[hostio.Value](handle.Handle(res.value))
		if err != nil {
			C.cgx_release_reference(res.value)
			t.Fatal(err)
		}
		return res.value, el
	}
	v0, el0 := newInt64(10)
	defer C.cgx_release_reference(v0)
	v1, el1 := newInt64(20)
	defer C.cgx_release_reference(v1)

	emptySlice, err := elements.NewSlice(ir.IntSliceType(), nil)
	if err != nil {
		t.Fatal(err)
	}
	rawSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{el0, el1})
	if err != nil {
		t.Fatal(err)
	}
	namedSlice := elements.NewNamedType(&ir.NamedType{Underlying: ir.TypeExpr(nil, ir.IntSliceType())}, rawSlice)
	for _, tc := range []struct {
		name string
		val  hostio.Value
		want []int64
	}{
		{name: "empty", val: emptySlice},
		{name: "slice", val: rawSlice, want: []int64{10, 20}},
		{name: "named_slice", val: namedSlice, want: []int64{10, 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := C.cgx_value(handle.Wrap[hostio.Value](tc.val))
			defer C.cgx_release_reference(h)
			res := C.cgx_value_slice_elements(h)
			if res.error != Null {
				defer C.cgx_release_reference(C.cgx_handle(res.error))
				t.Fatalf("unexpected error: %v", GoError(Error(res.error)))
			}
			released := false
			defer func() {
				if !released {
					C.cgx_release_references(res.elements, res.num_elements)
					C.cgx_free_value_slice_elements_result(&res)
				}
			}()
			if int(res.num_elements) != len(tc.want) {
				t.Fatalf("num_elements = %d, want %d", res.num_elements, len(tc.want))
			}
			if len(tc.want) == 0 && res.elements != nil {
				t.Fatalf("elements = %v, want nil", res.elements)
			}
			for i, elemHandle := range unsafe.Slice(res.elements, res.num_elements) {
				got := C.cgx_value_get_int64(elemHandle)
				if got.error != Null {
					defer C.cgx_release_reference(C.cgx_handle(got.error))
					t.Fatalf("element %d: %v", i, GoError(Error(got.error)))
				}
				if int64(got.value) != tc.want[i] {
					t.Errorf("element %d = %d, want %d", i, got.value, tc.want[i])
				}
			}
			released = true
			C.cgx_release_references(res.elements, res.num_elements)
			C.cgx_free_value_slice_elements_result(&res)
			if res.elements != nil || res.num_elements != 0 {
				t.Errorf("after first free: got (%v, %d), want (nil, 0)", res.elements, res.num_elements)
			}
			C.cgx_free_value_slice_elements_result(&res)
			if res.elements != nil || res.num_elements != 0 {
				t.Errorf("after second free: got (%v, %d), want (nil, 0)", res.elements, res.num_elements)
			}
		})
	}

	t.Run("free_nil", func(t *testing.T) {
		C.cgx_free_value_slice_elements_result(nil)
	})

	badSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{el0, nonValueElement{}})
	if err != nil {
		t.Fatal(err)
	}
	badHandle := C.cgx_value(handle.Wrap[hostio.Value](badSlice))
	defer C.cgx_release_reference(badHandle)

	releasedHandle, _ := newInt64(99)
	C.cgx_release_reference(releasedHandle)

	for _, tc := range []struct {
		name     string
		h        C.cgx_value
		wantErrs []string
	}{
		{name: "zero_handle", h: 0, wantErrs: []string{"cgx_value_slice_elements: invalid handle 0"}},
		{name: "released_handle", h: releasedHandle, wantErrs: []string{fmt.Sprintf("cgx_value_slice_elements: invalid handle %d (released or never created)", releasedHandle)}},
		{name: "device_handle", h: C.cgx_value(dev), wantErrs: []string{fmt.Sprintf("cgx_value_slice_elements: invalid handle %d:", dev), "cannot convert *core.DeviceSetup to hostio.Value"}},
		{name: "non_slice", h: v0, wantErrs: []string{"cannot convert *hostio.DeviceArray to *elements.Slice"}},
		{name: "non_value_element", h: badHandle, wantErrs: []string{"cannot use slice element 1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := C.cgx_value_slice_elements(tc.h)
			if res.elements != nil || res.num_elements != 0 {
				t.Errorf("got (%v, %d), want (nil, 0)", res.elements, res.num_elements)
			}
			if res.error == Null {
				t.Fatal("error = 0, want non-zero handle")
			}
			defer C.cgx_release_reference(C.cgx_handle(res.error))
			got := GoError(Error(res.error)).Error()
			for _, wantErr := range tc.wantErrs {
				if !strings.Contains(got, wantErr) {
					t.Errorf("error = %q, want substring %q", got, wantErr)
				}
			}
		})
	}
}

const (
	invalidHandlePanicCaseEnv = "GOCGX_INVALID_HANDLE_PANIC_CASE"
	invalidHandlePrefix       = "GOCGX_TEST_HANDLE="
)

func runInvalidHandlePanicCase(t *testing.T, panicCase string) {
	switch panicCase {
	case "zero_handle":
		C.cgx_value_kind_of(0)
	case "released_handle":
		_, dev, _, err := Setup(nil)
		if err != nil {
			t.Fatal(err)
		}
		val := C.cgx_value_new_int64(C.cgx_device(dev), 42)
		if val.error != Null {
			t.Fatal(GoError(Error(val.error)))
		}
		released := val.value
		C.cgx_release_reference(released)
		fmt.Printf("\n%s%d\n", invalidHandlePrefix, released)
		C.cgx_package_ir_build_for(0, C.cgx_device(released))
	case "wrong_type_handle":
		_, dev, _, err := Setup(nil)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("\n%s%d\n", invalidHandlePrefix, dev)
		C.cgx_value_kind_of(C.cgx_value(dev))
	default:
		t.Fatalf("unknown panic case %q", panicCase)
	}
	t.Fatalf("expected panic for %q, got none", panicCase)
}

func invalidHandleSubprocessEnv(panicCase string) []string {
	stripPrefixes := []string{
		"TEST_PREMATURE_EXIT_FILE=",
		"XML_OUTPUT_FILE=",
		"XML_EXTRA_PROPERTIES_FILE=",
		"GUNIT_OUTPUT=",
		"GO_TEST_CHATTY_OUTPUT=",
		"TESTBRIDGE_TEST_ONLY=",
		"TEST_SHARD_INDEX=",
		"TEST_TOTAL_SHARDS=",
		"TEST_SHARD_STATUS_FILE=",
		invalidHandlePanicCaseEnv + "=",
	}
	var env []string
	for _, entry := range os.Environ() {
		strip := false
		for _, prefix := range stripPrefixes {
			if strings.HasPrefix(entry, prefix) {
				strip = true
				break
			}
		}
		if !strip {
			env = append(env, entry)
		}
	}
	return append(env, invalidHandlePanicCaseEnv+"="+panicCase)
}

func extractTestHandleID(output string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		if id, ok := strings.CutPrefix(line, invalidHandlePrefix); ok {
			return strings.TrimSpace(id), true
		}
	}
	return "", false
}

// TestInvalidHandlePanic tests that exports without an error result panic with a clear message when
// given a zero, released, or wrong-type handle.
// Each case runs in a subprocess so the unrecovered Go panic aborts the child process as in
// production instead of unwinding across a CGo frame into recover(), which skips CGo traceback
// context release.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestInvalidHandlePanic(t *testing.T) {
	if panicCase := os.Getenv(invalidHandlePanicCaseEnv); panicCase != "" {
		runInvalidHandlePanicCase(t, panicCase)
		return
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() failed: %v", err)
	}
	testName := t.Name()

	for _, tc := range []struct {
		desc        string
		needHandle  bool
		wantSubstrs func(handleID string) []string
	}{
		{
			desc: "zero_handle",
			wantSubstrs: func(string) []string {
				return []string{
					"cgx_value_kind_of: invalid handle 0 (zero handle), want a handle to a hostio.Value",
				}
			},
		},
		{
			desc:       "released_handle",
			needHandle: true,
			wantSubstrs: func(handleID string) []string {
				return []string{
					fmt.Sprintf("cgx_package_ir_build_for: device: invalid handle %s (released or never created), want a handle to a *core.DeviceSetup", handleID),
				}
			},
		},
		{
			desc:       "wrong_type_handle",
			needHandle: true,
			wantSubstrs: func(handleID string) []string {
				return []string{
					fmt.Sprintf("cgx_value_kind_of: invalid handle %s:", handleID),
					"cannot convert *core.DeviceSetup to hostio.Value",
				}
			},
		},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			cmd := exec.Command(exe, fmt.Sprintf("-test.run=^%s$", testName))
			cmd.Env = invalidHandleSubprocessEnv(tc.desc)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("subprocess exited with status 0, want panic exit status 2\noutput:\n%s", out)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("subprocess failed with unexpected error %v\noutput:\n%s", err, out)
			}
			if got := exitErr.ExitCode(); got != 2 {
				t.Fatalf("subprocess exit code = %d, want 2 (Go unrecovered panic)\noutput:\n%s", got, out)
			}

			got := string(out)
			var handleID string
			if tc.needHandle {
				var ok bool
				handleID, ok = extractTestHandleID(got)
				if !ok || handleID == "" {
					t.Fatalf("missing %q line in subprocess output:\n%s", invalidHandlePrefix, got)
				}
			}
			for _, want := range tc.wantSubstrs(handleID) {
				if !strings.Contains(got, want) {
					t.Errorf("subprocess output missing substring %q\noutput:\n%s", want, got)
				}
			}
		})
	}
}

// TestValueShapeAfterFinalize tests that cgx_value_shape returns a zero shape
// handle without panicking after the device value or backend has been finalized.
// The test is not in a _test.go file because Go does not support CGo in test files.
func TestValueShapeAfterFinalize(t *testing.T) {
	defer cgxtesting.CheckHandleCount(t, handle.Count())
	rtm, dev, finalize, err := Setup(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finalize()

	arr1, err := Send(dev, C.CGX_FLOAT32, []float32{1, 2}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(arr1))

	arr2, err := Send(dev, C.CGX_FLOAT32, []float32{3, 4}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer C.cgx_release_reference(C.cgx_handle(arr2))

	liveShape := C.cgx_value_shape(C.cgx_value(arr1))
	if liveShape == Null {
		t.Fatalf("cgx_value_shape(%v) before Finalize = 0, want non-zero handle", arr1)
	}
	C.cgx_release_reference(C.cgx_handle(liveShape))

	valGo, err := handle.Unwrap[hostio.Value](handle.Handle(arr1))
	if err != nil {
		t.Fatalf("Unwrap() unexpected error: %v", err)
	}
	if err := elements.Finalize(valGo); err != nil {
		t.Fatalf("elements.Finalize() unexpected error: %v", err)
	}
	if got := C.cgx_value_shape(C.cgx_value(arr1)); got != Null {
		C.cgx_release_reference(C.cgx_handle(got))
		t.Errorf("cgx_value_shape(%v) after buffer Finalize = %v, want 0", arr1, got)
	}

	rtmGo, err := handle.Unwrap[*api.Runtime](handle.Handle(rtm))
	if err != nil {
		t.Fatalf("Unwrap[*api.Runtime]() unexpected error: %v", err)
	}
	rtmGo.Backend().Finalize()
	if got := C.cgx_value_shape(C.cgx_value(arr2)); got != Null {
		C.cgx_release_reference(C.cgx_handle(got))
		t.Errorf("cgx_value_shape(%v) after Backend.Finalize = %v, want 0", arr2, got)
	}
}
