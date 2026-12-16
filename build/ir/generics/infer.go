// Copyright 2025 Google LLC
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

package generics

import (
	"fmt"
	"reflect"

	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	unifier struct {
		fetcher      ir.Fetcher
		defined      []ir.GenericValue
		tparamFields []*ir.Field
	}

	argUnifier struct {
		*unifier
		isVarArgs bool
		param     *ir.Field
		arg       ir.Expr
	}
)

var _ = (ir.Unifier)(&argUnifier{})

func (uni *unifier) paramPos(genParam ir.GenericParam) (int, bool) {
	paramField := genParam.OrigField()
	if paramField == nil {
		return -1, false
	}
	pos := paramField.Pos
	if pos < 0 || pos >= len(uni.tparamFields) || uni.tparamFields[pos] != paramField {
		return -1, false
	}
	return pos, true
}

func (uni *unifier) HasParam(genParam ir.GenericParam) bool {
	_, ok := uni.paramPos(genParam)
	return ok
}

func (uni *unifier) specialiseRemainingNumbers() bool {
	for i, v := range uni.defined {
		if v == nil {
			// The type has not been defined with inference.
			continue
		}
		knd := v.DefinedType().Kind()
		if !irkind.IsNumber(knd) {
			continue
		}
		genericIdentType, ok := v.Generic().(*ir.GenericTypeParam)
		if !ok {
			continue
		}
		tp := ir.DefaultNumberType(knd)
		uni.defined[i] = ir.NewTypeGenericValue(genericIdentType, tp)
	}
	return true
}

func (uni *argUnifier) Source() ast.Expr {
	return uni.arg.Expr()
}

func (uni *argUnifier) Err() *fmterr.Appender {
	return uni.fetcher.Err()
}

func (uni *argUnifier) specialiseNumber(genType *ir.GenericTypeParam, defined ir.GenericValue, typ ir.Type) ir.Type {
	definedType := defined.DefinedType()
	if !irkind.IsNumber(definedType.Kind()) {
		return definedType
	}
	if irkind.IsNumber(typ.Kind()) {
		return definedType
	}
	if !ir.CanBeNumber(typ) {
		return definedType
	}
	genericIdentType, ok := defined.Generic().(*ir.GenericTypeParam)
	if !ok {
		return definedType
	}
	uni.defined[genType.OrigField().Pos] = ir.NewTypeGenericValue(genericIdentType, typ)
	return typ
}

func invalidGenericType(genType *ir.GenericTypeParam) *ir.TypeGenericValue {
	return ir.NewTypeGenericValue(genType, ir.InvalidType())
}

func (uni *argUnifier) assignableTo(genType *ir.GenericTypeParam, typ ir.Type) (int, bool) {
	field := genType.OrigField()
	pos := field.Pos
	ok, err := ir.AssignableTo(uni.fetcher, typ, field.Type())
	if err != nil {
		uni.defined[pos] = invalidGenericType(genType)
		return pos, uni.fetcher.Err().AppendAt(uni.arg.Node(), err)
	}
	if ok {
		return pos, true
	}
	uni.defined[pos] = invalidGenericType(genType)
	from := uni.fetcher.File()
	info := ""
	if genType, isGenType := typ.(*ir.GenericTypeParam); isGenType {
		info = fmt.Sprintf(" (%s)", genType.OrigField().Type().ReferString(from))
	}
	return pos, uni.fetcher.Err().Appendf(uni.arg.Node(), "%s%s does not satisfy %s", typ.ReferString(from), info, field.Type().ReferString(from))
}

func (uni *argUnifier) DefineType(genType *ir.GenericTypeParam, typ ir.Type) bool {
	if _, ok := uni.paramPos(genType); !ok {
		return true
	}
	pos, ok := uni.assignableTo(genType, typ)
	if !ok {
		return false
	}
	defined := uni.defined[pos]
	if defined == nil {
		uni.defined[pos] = ir.NewTypeGenericValue(genType, typ)
		return true
	}
	definedType := uni.specialiseNumber(genType, defined, typ)
	if !ir.IsValid(definedType) || !ir.IsValid(typ) {
		return false
	}
	eq, err := typ.AssignableTo(uni.fetcher, definedType)
	if err != nil {
		return uni.fetcher.Err().AppendAt(uni.arg.Node(), err)
	}
	if !eq {
		from := uni.fetcher.File()
		return uni.fetcher.Err().Appendf(uni.arg.Node(), "type %s does not match type %s for %s", typ.ReferString(from), definedType.ReferString(from), genType.OrigField().Name.Name)
	}
	return true
}

func (uni *argUnifier) defineVarArgsNonType(pos int, genAxis *ir.GenericNonTypeParam, expr ir.Expr) bool {
	nonTypeSlice, isSlice := ir.Underlying(genAxis.Type()).(*ir.SliceType)
	if !isSlice {
		from := uni.fetcher.File()
		elType := expr.Type().ReferString(from)
		return uni.fetcher.Err().Appendf(uni.arg.Node(), "cannot assign %s to %s (expect []%s)", elType, genAxis.Type().ReferString(from), elType)
	}
	sliceElement, ok := nonTypeSlice.ElementType()
	if !ok {
		return false
	}
	if !AssignTo(uni.fetcher, expr, genAxis, sliceElement) {
		return false
	}
	defined := uni.defined[pos]
	var sliceLit *ir.SliceLitExpr
	if defined == nil {
		sliceLit = &ir.SliceLitExpr{
			Src:  expr.Expr(),
			Typ:  genAxis.Type(),
			Elts: []ir.Expr{},
		}
		uni.defined[pos] = ir.NewNonTypeGenericValue(genAxis, sliceLit)
	} else {
		var sliceLitOk bool
		sliceLit, sliceLitOk = defined.Value().(*ir.SliceLitExpr)
		if !sliceLitOk {
			return uni.fetcher.Err().AppendInternalf(uni.arg.Node(), "cannot convert %T to %s", defined.Value(), reflect.TypeFor[*ir.SliceLitExpr]().String())
		}
	}
	sliceLit.Elts = append(sliceLit.Elts, expr)
	return true
}

func (uni *argUnifier) DefineNonType(genAxis *ir.GenericNonTypeParam, expr ir.Expr) bool {
	pos, ok := uni.paramPos(genAxis)
	if !ok {
		return true
	}
	if uni.isVarArgs {
		return uni.defineVarArgsNonType(pos, genAxis, expr)
	}
	if !AssignTo(uni.fetcher, expr, genAxis, genAxis.Type()) {
		return false
	}
	defined := uni.defined[pos]
	if defined == nil {
		uni.defined[pos] = ir.NewNonTypeGenericValue(genAxis, expr)
		return true
	}
	nonType, isNonType := defined.(*ir.NonTypeGenericValue)
	if !isNonType {
		from := uni.fetcher.File()
		return uni.fetcher.Err().AppendInternalf(uni.arg.Node(), "cannot compare value %s to type parameter %s (type: %s)", expr.SourceString(from), defined.Name(), defined.DefinedType().ReferString(from))
	}
	isEqual, err := nonType.Equal(uni.fetcher, expr)
	if err != nil {
		return uni.fetcher.Err().AppendAt(uni.arg.Node(), err)
	}
	if !isEqual {
		from := uni.fetcher.File()
		return uni.fetcher.Err().Appendf(uni.arg.Node(), "%s does not match inferred value %s for %s", expr.SourceString(from), nonType.Value().SourceString(from), nonType.Generic().NameDef().Name)
	}
	return true
}

// Infer the type parameters of a function given a list of argument expressions.
func Infer(fetcher ir.Fetcher, fExpr *ir.FuncValExpr, args []ir.Expr) (*ir.FuncValExpr, bool) {
	ftype := fExpr.FuncType()
	uni := &unifier{
		fetcher:      fetcher,
		defined:      append([]ir.GenericValue{}, ftype.GenParams.Values...),
		tparamFields: ftype.Origin().Generics().Fields.Fields(),
	}
	ok := true
	params := ftype.Params.Fields()
	for i := range max(len(args), len(params)) {
		param, isVarArgs := ftype.ArgIndexToParamField(i)
		if isVarArgs && i >= len(args) {
			// The var args has no argument.
			continue
		}
		argUni := &argUnifier{unifier: uni, param: param, arg: args[i], isVarArgs: isVarArgs}
		toUnify := param.Type()
		if isVarArgs {
			toUnify = ftype.VarArgs.Typ.DType.Val()
		}
		if argOk := toUnify.UnifyWith(argUni, argUni.arg.Type()); !argOk {
			ok = false
		}
	}
	if !ok {
		return fExpr, false
	}
	if !uni.specialiseRemainingNumbers() {
		return fExpr, false
	}
	spec := newSpecialiser(fetcher.File(), fExpr, fetcher, fTypeError(fExpr), fExpr.FuncType(), uni.defined)
	ftypeInfer, ok := ftype.SpecialiseFType(spec)
	return fExpr.NewFType(ftypeInfer), ok
}
