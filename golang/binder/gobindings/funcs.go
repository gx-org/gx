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

package gobindings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/golang/binder/bindings"
)

type function struct {
	*binder
	ir.PkgFunc
	FuncIndex int
}

func (b *binder) newFunc(f ir.PkgFunc, i int) (*function, error) {
	return &function{
		binder:    b,
		PkgFunc:   f,
		FuncIndex: i,
	}, nil
}

// buildFuncs collects all the functions of the package for which Go bindings are generated.
// Functions with non-type generic parameters are returned separately from the other functions.
func (b *binder) buildFuncs() ([]*function, []*function, error) {
	var funcs, genericFuncs []*function
	for i, gxFunc := range b.Package.Decls.Funcs {
		if !canBindFunc(gxFunc) {
			continue
		}
		fn, err := b.newFunc(gxFunc, i)
		if err != nil {
			return nil, nil, err
		}
		if gxFunc.FuncType().GenParams.Fields.Len() > 0 {
			genericFuncs = append(genericFuncs, fn)
		} else {
			funcs = append(funcs, fn)
		}
	}
	return funcs, genericFuncs, nil
}

// canBindFunc returns true if Go bindings can be generated for a package function.
func canBindFunc(gxFunc ir.PkgFunc) bool {
	if _, isGX := gxFunc.(*ir.FuncDecl); !isGX || !ir.IsExported(gxFunc.Name()) {
		return false
	}
	fType := gxFunc.FuncType()
	if fType == nil || fType.Receiver != nil {
		return false
	}
	for _, field := range fType.GenParams.Fields.Fields() {
		if !ir.IsNonTypeGeneric(field.Type()) {
			return false
		}
	}
	for _, field := range append(fType.Params.Fields(), fType.Results.Fields()...) {
		if bindings.CanBeOnDevice(field.Type()) != nil {
			return false
		}
	}
	return true
}

func (b *binder) Methods() []*function {
	var funcs []*function
	for _, namedType := range b.NamedTypes {
		funcs = append(funcs, toFuncs(namedType.Methods())...)
	}
	return funcs
}

func (b *binder) FunctionsAndMethods() []*function {
	return append(b.Methods(), b.Funcs...)
}

func (f function) RecvTypeName() string {
	recv := f.FuncType().ReceiverField()
	if recv == nil {
		return ""
	}
	return recv.Type().(*ir.NamedType).NameDef().Name
}

func (f function) ReceiverField() (string, error) {
	recvName := nameFromRecv(f.FuncType().ReceiverField())
	if recvName == "" {
		return "", nil
	}
	return fmt.Sprintf("receiver handle%s", recvName), nil
}

func outputN(i int) string {
	return fmt.Sprintf("out%d", i)
}

func argN(i int) string {
	return fmt.Sprintf("arg%d", i)
}

func genArgN(i int) string {
	return fmt.Sprintf("gen%d", i)
}

func hasStructIn(fields *ir.FieldList) bool {
	for _, grp := range fields.List {
		if grp.Type.Val().Kind() == irkind.Struct {
			return true
		}
	}
	return false
}

func (f function) DefinePackageVariable() string {
	fType := f.FuncType()
	if !hasStructIn(fType.Results) {
		return ""
	}
	if fType.GenParams.Fields.Len() > 0 {
		return "t := handle.Types\n\t"
	}
	if fType.ReceiverField() == nil {
		return "t := f.handle.Types\n\t"
	}
	return "t := recv.handle.pkg.handle.Types\n\t"
}

func (f function) ProcessDeviceOutput() (string, error) {
	fields := f.FuncType().Results.Fields()
	lines := []string{""}
	for i, field := range fields {
		fieldLines, err := f.setTargetFromSourceType(outputN(i), fmt.Sprintf("outputs[%d]", i), field.Type())
		if err != nil {
			return "", err
		}
		lines = slices.Concat(lines, fieldLines)
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n\t"), nil
}

// genericHostValue returns the Go expression converting the Go value of a generic parameter into a host value.
func (f function) genericHostValue(name string, typ ir.Type) (string, error) {
	if typ.Kind() == irkind.Struct {
		// The Go value of a structure is the Go structure generated for its type.
		return name, nil
	}
	constructor := "types."
	if slice, isSlice := ir.Underlying(typ).(*ir.SliceType); isSlice {
		constructor += "Array"
		typ = slice.DType.Val()
	}
	goType, err := f.nameGoType(typ)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%s(%s)", constructor, strings.ToUpper(goType[:1])+goType[1:], name), nil
}

type backendArgument struct {
	Value string // Go expression of a value implementing types.Bridger.
	Name  string
	Type  string
}

// GenericBackendArguments returns the values of the generic parameters passed to the backend.
func (f function) GenericBackendArguments() ([]backendArgument, error) {
	var args []backendArgument
	for i, field := range f.FuncType().GenParams.Fields.Fields() {
		hostValue, err := f.genericHostValue(genArgN(i), field.Type())
		if err != nil {
			return nil, err
		}
		args = append(args, backendArgument{Value: hostValue, Name: fmt.Sprint(field.Name), Type: field.Type().ReferString(nil)})
	}
	return args, nil
}

// ParameterBackendArguments returns the values of the parameters passed to the backend.
func (f function) ParameterBackendArguments() []backendArgument {
	var args []backendArgument
	for i, field := range f.FuncType().Params.Fields() {
		args = append(args, backendArgument{Value: argN(i), Name: fmt.Sprint(field.Name), Type: field.Type().ReferString(nil)})
	}
	return args
}

// BackendArguments returns the values passed to the backend:
// the values of the generic parameters followed by the values of the parameters.
func (f function) BackendArguments() ([]backendArgument, error) {
	args, err := f.GenericBackendArguments()
	if err != nil {
		return nil, err
	}
	return append(args, f.ParameterBackendArguments()...), nil
}

type genericParameter struct {
	Func  *function
	Pos   int
	field *ir.Field
}

// GoType returns the Go type of the Go parameter storing the value of the generic parameter.
func (gp genericParameter) GoType() (string, error) {
	if gp.field.Type().Kind() == irkind.Struct {
		return gp.Func.bridgerType(gp.field.Type())
	}
	return gp.Func.nameGoType(gp.field.Type())
}

// GXName returns the name of the generic parameter in GX.
func (gp genericParameter) GXName() string {
	return gp.field.Name.Name
}

// ArgName returns the name of the Go parameter storing the value of the generic parameter.
func (gp genericParameter) ArgName() string {
	return genArgN(gp.Pos)
}

// StructName returns the name of the Go structure specialising the generic parameter.
func (gp genericParameter) StructName() string {
	return fmt.Sprintf("generic%sGParam%d", gp.Func.Name(), gp.Pos)
}

// GXValue returns the Go expression converting the value of the generic parameter into a GX value.
func (gp genericParameter) GXValue() (string, error) {
	hostValue, err := gp.Func.genericHostValue(gp.ArgName(), gp.field.Type())
	if err != nil {
		return "", err
	}
	return hostValue + ".Bridge().GXValue()", nil
}

// IsLast returns true if the generic parameter is the last generic parameter of the function.
func (gp genericParameter) IsLast() bool {
	return gp.Pos == gp.Func.FuncType().GenParams.Fields.Len()-1
}

// Previous returns the generic parameter before this generic parameter.
func (gp genericParameter) Previous() (genericParameter, error) {
	if gp.Pos == 0 {
		return genericParameter{}, fmt.Errorf("generic parameter %s is the first generic parameter of %s", gp.GXName(), gp.Func.Name())
	}
	return gp.Func.GenericParameters()[gp.Pos-1], nil
}

// Next returns the generic parameter following this generic parameter.
func (gp genericParameter) Next() (genericParameter, error) {
	if gp.IsLast() {
		return genericParameter{}, fmt.Errorf("generic parameter %s is the last generic parameter of %s", gp.GXName(), gp.Func.Name())
	}
	return gp.Func.GenericParameters()[gp.Pos+1], nil
}

// GenericParameters returns the Go parameters for the non-type generic parameters of the function.
func (f function) GenericParameters() []genericParameter {
	fields := f.FuncType().GenParams.Fields.Fields()
	gparams := make([]genericParameter, len(fields))
	for i, field := range fields {
		gparams[i] = genericParameter{Func: &f, Pos: i, field: field}
	}
	return gparams
}

// Arguments returns the names of the Go parameters for the non-type generic parameters of the function.
func (f function) Arguments() string {
	fields := f.FuncType().Params.Fields()
	args := make([]string, len(fields))
	for i := range fields {
		args[i] = argN(i)
	}
	return strings.Join(args, ", ")
}

func (f function) Parameters() (string, error) {
	fields := f.FuncType().Params.Fields()
	params := make([]string, len(fields))
	for i, field := range fields {
		typeS, err := f.bridgerType(field.Group.Type.Val())
		if err != nil {
			return "", err
		}
		params[i] = argN(i) + " " + typeS
	}
	return strings.Join(params, ", "), nil
}

func (f function) Returns() (string, error) {
	fields := f.FuncType().Results.Fields()
	returns := make([]string, len(fields))
	for i := range fields {
		returns[i] = outputN(i)
	}
	return strings.Join(returns, ", "), nil
}

func (f function) Results() (string, error) {
	fields := f.FuncType().Results.Fields()
	results := make([]string, len(fields))
	for i, field := range fields {
		typeS, err := f.binder.bridgerType(field.Group.Type.Val())
		if err != nil {
			return "", err
		}
		results[i] = "_ " + typeS
	}
	return strings.Join(results, ", "), nil
}
