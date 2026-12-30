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

// Package concrete computes concrete types from generic types.
package concrete

import (
	"fmt"
	"slices"

	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
)

// TypeElement is an element encapsulating a type.
// For example, the value of a generic type parameter in a frame (elements.GenericType).
type TypeElement interface {
	ir.Element
	Value() ir.Type
}

func isConcreteIntLiteral(expr ir.Expr) bool {
	if _, ok := ir.IntLiteral(expr); !ok {
		return false
	}
	cast, isCast := expr.(*ir.NumberCastExpr)
	return !isCast || irkind.IsConcrete(cast.Typ.Kind())
}

func canConvertToExpr(element ir.Element) bool {
	bare := ir.BareValue(element)
	if _, ok := bare.(ir.WithExpr); !ok {
		return false
	}
	if container, ok := bare.(coreiface.WithElements); ok {
		for _, child := range container.Elements() {
			if !canConvertToExpr(child) {
				return false
			}
		}
	}
	return true
}

func concreteTypeParam(fr ir.Evaluator, tp *ir.GenericTypeParam, done concretized) (ir.Type, error) {
	typeExpr := &ir.Ident{
		Src:  tp.OrigField().Name,
		Stor: tp,
	}
	el, err := fr.EvalExpr(typeExpr)
	if err != nil {
		if undef.Is(err) {
			return tp, nil
		}
		return nil, fmterr.Internalf("cannot cast to %s: %v", tp.ReferString(fr.File()), err)
	}
	typeEl, isType := ir.BareValue(el).(TypeElement)
	if !isType {
		return nil, fmterr.Internalf("element %T is not a type", el)
	}
	val := typeEl.Value()
	if ntp, ok := val.(*ir.NamedType); ok {
		return concreteNamedType(fr, ntp, done)
	}
	return val, nil
}

func isVarArgsIndex(expr ir.Expr) bool {
	switch exprT := expr.(type) {
	case *ir.VarArgsIndex:
		return true
	case *ir.UnpackExpr:
		return isVarArgsIndex(exprT.X)
	case *ir.ParenExpr:
		return isVarArgsIndex(exprT.X)
	}
	return false
}

// evalAxisExpr returns nil when the axis does not change.
func evalAxisExpr(fr ir.Evaluator, x ir.Expr) ([]ir.AxisLengths, error) {
	if isConcreteIntLiteral(x) || isVarArgsIndex(x) {
		return nil, nil
	}
	el, err := fr.EvalExpr(x)
	if err != nil {
		if undef.Is(err) {
			return nil, nil
		}
		return nil, err
	}
	if !canConvertToExpr(el) {
		return nil, nil
	}
	xs, err := ir.ToExpr(fr, nil, el)
	if err != nil {
		return nil, err
	}
	axlens := make([]ir.AxisLengths, 0, len(xs))
	for _, x := range xs {
		sliceLit, isSliceLit := x.(*ir.SliceLitExpr)
		if !isSliceLit {
			axlens = append(axlens, &ir.AxisExpr{X: x})
			continue
		}
		for _, elt := range sliceLit.Elts {
			axlens = append(axlens, &ir.AxisExpr{X: elt})
		}
	}
	return axlens, nil
}

// concreteAxisLength returns nil when axis does not change.
func concreteAxisLength(fr ir.Evaluator, axis ir.AxisLengths) ([]ir.AxisLengths, error) {
	switch axisT := axis.(type) {
	case *ir.AxisExpr:
		return evalAxisExpr(fr, axisT.X)
	case *ir.AxisInfer:
		if axisT.X == nil {
			return nil, nil
		}
		crAxis, err := concreteAxisLength(fr, axisT.X)
		if err != nil {
			return nil, err
		}
		if crAxis == nil {
			return []ir.AxisLengths{axisT.X}, nil
		}
		return crAxis, nil
	default:
		return nil, fmterr.Internalf("cannot convert axis %s:%T to a concrete axis", axisT.SourceString(fr.File()), axisT)
	}
}

// concreteAxisLengths returns nil when no axis changed.
func concreteAxisLengths(fr ir.Evaluator, axes []ir.AxisLengths) ([]ir.AxisLengths, error) {
	var crs []ir.AxisLengths
	for i, ax := range axes {
		crAxis, err := concreteAxisLength(fr, ax)
		if err != nil {
			return nil, err
		}
		if crAxis == nil {
			if crs != nil {
				crs = append(crs, ax)
			}
			continue
		}
		if crs == nil {
			crs = make([]ir.AxisLengths, 0, len(axes))
			crs = append(crs, axes[:i]...)
		}
		crs = append(crs, crAxis...)
	}
	return crs, nil
}

func concreteRank(fr ir.Evaluator, rnk ir.ArrayRank) (ir.ArrayRank, error) {
	switch rnkT := rnk.(type) {
	case *ir.Rank:
		axes, err := concreteAxisLengths(fr, rnkT.Ax)
		if err != nil || axes == nil {
			return rnk, err
		}
		return &ir.Rank{Src: rnkT.Src, Ax: axes}, nil
	case *ir.RankInfer:
		if rnkT.Rank() == nil {
			return rnkT, nil
		}
		return concreteRank(fr, rnkT.Rank())
	default:
		return rnk, fmterr.Internalf("cannot convert rank %s:%T to a concrete rank", rnk.SourceString(fr.File()), rnkT)
	}
}

func concreteNonTypeGenericValue(fr ir.Evaluator, gv *ir.NonTypeGenericValue) (*ir.NonTypeGenericValue, error) {
	val := gv.Value()
	if isConcreteIntLiteral(val) || isVarArgsIndex(val) {
		return gv, nil
	}
	el, err := fr.EvalExpr(val)
	if err == nil {
		if !canConvertToExpr(el) {
			return gv, nil
		}
		var expr ir.Expr
		if expr, err = ir.ToSingleExpr(fr, val.Expr(), el); err == nil {
			return ir.NewNonTypeGenericValue(gv.Generic().(*ir.GenericNonTypeParam), expr), nil
		}
	}
	if undef.Is(err) {
		return gv, nil
	}
	return nil, err
}

// concreteGenericValues returns nil when no generic value changed.
func concreteGenericValues(fr ir.Evaluator, srcValues []ir.GenericValue, done concretized) ([]ir.GenericValue, error) {
	var values []ir.GenericValue
	for i, gv := range srcValues {
		if gv == nil {
			continue
		}
		var cGV ir.GenericValue
		switch gvT := gv.(type) {
		case *ir.TypeGenericValue:
			cType, err := concreteType(fr, gvT.DefinedType(), done)
			if err != nil {
				return nil, err
			}
			if cType == gvT.DefinedType() {
				continue
			}
			cGV = ir.NewTypeExprGenericValue(gvT.Generic().(*ir.GenericTypeParam), ir.TypeExpr(gvT.Value().Expr(), cType))
		case *ir.NonTypeGenericValue:
			cNonType, err := concreteNonTypeGenericValue(fr, gvT)
			if err != nil {
				return nil, err
			}
			if cNonType == gvT {
				continue
			}
			cGV = cNonType
		default:
			return nil, fmterr.Internalf("cannot compute concrete generic value of %s:%T: not supported", gv.SourceString(fr.File()), gv)
		}
		if values == nil {
			values = make([]ir.GenericValue, len(srcValues))
			copy(values, srcValues)
		}
		values[i] = cGV
	}
	return values, nil
}

// concretized maps named types to their concrete types.
// It is used to terminate the computation on recursive types.
type concretized map[*ir.NamedType]*ir.NamedType

func concreteNamedType(fr ir.Evaluator, ntp *ir.NamedType, done concretized) (ir.Type, error) {
	if _, isStruct := ir.Underlying(ntp).(*ir.StructType); isStruct && len(ntp.GenParams.Values) == 0 {
		// A structure type with no generic parameters is already concrete.
		return ntp, nil
	}
	if cNamed, ok := done[ntp]; ok {
		// Recursive type: return the concrete type being computed.
		return cNamed, nil
	}
	values, err := concreteGenericValues(fr, ntp.GenParams.Values, done)
	if err != nil {
		return nil, err
	}
	res := *ntp
	if values != nil {
		res.GenParams.Values = values
	}
	done[ntp] = &res
	under, err := concreteType(fr, ntp.Underlying.Val(), done)
	if err != nil {
		return nil, err
	}
	if values == nil && under == ntp.Underlying.Val() {
		done[ntp] = ntp
		return ntp, nil
	}
	if st, isStruct := under.(*ir.StructType); isStruct && st.GenParams != nil {
		stCopy := *st
		stCopy.GenParams = &res.GenParams
		under = &stCopy
	}
	res.Underlying = ir.TypeExpr(ntp.Underlying.Expr(), under)
	return &res, nil
}

func concreteFieldList(fr ir.Evaluator, list *ir.FieldList, done concretized) (*ir.FieldList, error) {
	if list == nil {
		return nil, nil
	}
	// cList is created when the type of a group changes.
	// It shares the other groups and their fields with list:
	// these groups keep list as their parent.
	var cList *ir.FieldList
	for i, group := range list.List {
		groupType, err := concreteType(fr, group.Type.Val(), done)
		if err != nil {
			return nil, err
		}
		if groupType == group.Type.Val() {
			continue
		}
		if cList == nil {
			listCopy := *list
			listCopy.List = slices.Clone(list.List)
			cList = &listCopy
		}
		cGroup := &ir.FieldGroup{
			Src:    group.Src,
			Parent: cList,
			Type:   ir.TypeExpr(group.Type.Expr(), groupType),
			Anns:   group.Anns,
		}
		for _, field := range group.Fields {
			cField := *field
			cField.Orig = field.Origin()
			cField.Group = cGroup
			cGroup.Fields = append(cGroup.Fields, &cField)
		}
		cList.List[i] = cGroup
	}
	if cList == nil {
		return list, nil
	}
	return cList, nil
}

func concreteStructType(fr ir.Evaluator, st *ir.StructType, done concretized) (*ir.StructType, error) {
	fields, err := concreteFieldList(fr, st.Fields, done)
	if err != nil {
		return nil, err
	}
	if fields == st.Fields {
		return st, nil
	}
	cStruct := *st
	cStruct.Fields = fields
	return &cStruct, nil
}

// concreteSliceType returns a slice type with a concrete element type,
// copying st only if the element type changes.
func concreteSliceType(fr ir.Evaluator, st *ir.SliceType, done concretized) (*ir.SliceType, error) {
	dtype, err := concreteType(fr, st.DType.Val(), done)
	if err != nil {
		return nil, err
	}
	if dtype == st.DType.Val() {
		return st, nil
	}
	cSlice := *st
	cSlice.DType = ir.TypeExpr(st.DType.Expr(), dtype)
	return &cSlice, nil
}

func concreteVarArgsType(fr ir.Evaluator, vt *ir.VarArgsType, done concretized) (*ir.VarArgsType, error) {
	if vt == nil {
		return nil, nil
	}
	sliceType, err := concreteSliceType(fr, vt.Typ, done)
	if err != nil {
		return nil, err
	}
	if sliceType == vt.Typ {
		return vt, nil
	}
	cVarArgs := *vt
	cVarArgs.Typ = sliceType
	return &cVarArgs, nil
}

func concreteFieldPathType(fr ir.Evaluator, fp *ir.FieldPathType, done concretized) (*ir.FieldPathType, error) {
	values, err := concreteGenericValues(fr, fp.Generics().Values, done)
	if err != nil || values == nil {
		return fp, err
	}
	cFP := *fp
	cFP.Generics().Values = values
	return &cFP, nil
}

func concreteTupleType(fr ir.Evaluator, tt *ir.TupleType, done concretized) (*ir.TupleType, error) {
	var cTypes []ir.Type
	for i, t := range tt.Types {
		ct, err := concreteType(fr, t, done)
		if err != nil {
			return nil, err
		}
		if ct == t {
			continue
		}
		if cTypes == nil {
			cTypes = make([]ir.Type, len(tt.Types))
			copy(cTypes, tt.Types)
		}
		cTypes[i] = ct
	}
	if cTypes == nil {
		return tt, nil
	}
	cTuple := *tt
	cTuple.Types = cTypes
	return &cTuple, nil
}

func concreteFuncType(fr ir.Evaluator, ft *ir.FuncType, done concretized) (*ir.FuncType, error) {
	receiver, err := concreteFieldList(fr, ft.Receiver, done)
	if err != nil {
		return nil, err
	}
	params, err := concreteFieldList(fr, ft.Params, done)
	if err != nil {
		return nil, err
	}
	results, err := concreteFieldList(fr, ft.Results, done)
	if err != nil {
		return nil, err
	}
	varArgs, err := concreteVarArgsType(fr, ft.VarArgs, done)
	if err != nil {
		return nil, err
	}
	if receiver == ft.Receiver && params == ft.Params && results == ft.Results && varArgs == ft.VarArgs {
		return ft, nil
	}
	cFunc := *ft
	cFunc.Receiver = receiver
	cFunc.Params = params
	cFunc.Results = results
	cFunc.VarArgs = varArgs
	return &cFunc, nil
}

func concrete(fr ir.Evaluator, tp ir.Type, done concretized) (ir.Type, error) {
	switch tpT := tp.(type) {
	case *ir.GenericTypeParam:
		return concreteTypeParam(fr, tpT, done)
	case *ir.NamedType:
		return concreteNamedType(fr, tpT, done)
	case *ir.StructType:
		return concreteStructType(fr, tpT, done)
	case *ir.SliceType:
		return concreteSliceType(fr, tpT, done)
	case *ir.VarArgsType:
		return concreteVarArgsType(fr, tpT, done)
	case *ir.FieldPathType:
		return concreteFieldPathType(fr, tpT, done)
	case *ir.TupleType:
		return concreteTupleType(fr, tpT, done)
	case *ir.FuncType:
		return concreteFuncType(fr, tpT, done)
	}
	if irkind.IsConcrete(tp.Kind()) || tp.Kind() == irkind.String || tp.Kind() == irkind.Interface || tp.Kind() == irkind.Builtin || ir.IsUnknown(tp) {
		return tp, nil
	}
	return tp, fmterr.Internalf("cannot compute the concrete atomic type of %s:%T: not supported", tp.ReferString(fr.File()), tp)
}

func concreteArrayType(fr ir.Evaluator, tp ir.ArrayType, done concretized) (ir.ArrayType, error) {
	dtype, err := concreteType(fr, tp.DataType(), done)
	if err != nil {
		return tp, err
	}
	rank, err := concreteRank(fr, tp.Rank())
	if err != nil {
		return tp, err
	}
	if dtype == tp.DataType() && rank == tp.Rank() {
		return tp, nil
	}
	return ir.NewArrayType(tp.ArrayType(), dtype, rank), nil
}

// Concrete computes the concrete type.
func Concrete(fr ir.Evaluator, tp ir.Type) (ir.Type, error) {
	return concreteType(fr, tp, concretized{})
}

// FuncType computes the concrete type of a function type.
func FuncType(fr ir.Evaluator, ft *ir.FuncType) (*ir.FuncType, error) {
	cType, err := Concrete(fr, ft)
	if err != nil {
		return nil, err
	}
	// The concrete type of a function type is always a function type.
	return cType.(*ir.FuncType), nil
}

func concreteType(fr ir.Evaluator, tp ir.Type, done concretized) (_ ir.Type, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("cannot resolve type %s: %w", tp.ReferString(fr.File()), err)
		}
	}()
	arrayType, isArray := tp.(ir.ArrayType)
	if !isArray {
		return concrete(fr, tp, done)
	}
	if arrayType.Rank().IsAtomic() {
		// Avoid a infinite loop on the data type of an array.
		dtype, err := concrete(fr, arrayType.DataType(), done)
		if err != nil {
			return tp, err
		}
		if _, isParam := dtype.(*ir.GenericTypeParam); isParam {
			if dtype == arrayType.DataType() {
				return tp, nil
			}
			return ir.NewArrayType(arrayType.ArrayType(), dtype, arrayType.Rank()), nil
		}
		return dtype, nil
	}
	return concreteArrayType(fr, arrayType, done)
}
