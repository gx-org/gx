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
	"text/template"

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
		return "fty := handle.Factory\n\t"
	}
	if fType.ReceiverField() == nil {
		return "fty := pkg.handle.Factory\n\t"
	}
	return "fty := recv.handle.pkg.handle.Factory\n\t"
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

var backendArgumentsTmpl = template.Must(template.New("backendArgumentsTMPL").Parse(`[]hostio.Value{
{{- range .}}
		{{.Value}}.Bridge().GXValue(), // {{.Name}} {{.Type}}
{{- end}}
	}`))

// BackendArguments returns the values passed to the backend:
// the values of the generic parameters followed by the values of the parameters.
func (f function) BackendArguments() (string, error) {
	var args []backendArgument
	for i, field := range f.FuncType().GenParams.Fields.Fields() {
		hostValue, err := f.genericHostValue(genArgN(i), field.Type())
		if err != nil {
			return "", err
		}
		args = append(args, backendArgument{Value: hostValue, Name: fmt.Sprint(field.Name), Type: field.Type().ReferString(nil)})
	}
	for i, field := range f.FuncType().Params.Fields() {
		args = append(args, backendArgument{Value: argN(i), Name: fmt.Sprint(field.Name), Type: field.Type().ReferString(nil)})
	}
	if len(args) == 0 {
		return "nil", nil
	}
	return tmplExecute(backendArgumentsTmpl, args)
}

// GenericParameters returns the Go parameters for the non-type generic parameters of the function.
func (f function) GenericParameters() (string, error) {
	fields := f.FuncType().GenParams.Fields.Fields()
	params := make([]string, len(fields))
	for i, field := range fields {
		typeS, err := f.nameGoType(field.Type())
		if err != nil {
			return "", err
		}
		params[i] = genArgN(i) + " " + typeS
	}
	return strings.Join(params, ", "), nil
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
