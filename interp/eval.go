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

package interp

import (
	"go/token"
	"reflect"

	"github.com/pkg/errors"
	"github.com/gomlx/compute/dtypes/gotype"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
)

func concretizeType(fitp *Interpreter, node ir.Node, tp ir.Type) (ir.Type, error) {
	cType, err := concrete.Concrete(fitp.compEval(), tp)
	if err != nil {
		return nil, fmterr.Error(fitp.File().FileSet(), node.Node(), err)
	}
	return cType, nil
}

func evalFuncLit(fitp *Interpreter, lit *ir.FuncLit) (engine.Func, error) {
	fType, err := concrete.FuncType(fitp.compEval(), lit.FuncType())
	if err != nil {
		return nil, fmterr.Error(fitp.File().FileSet(), lit.Node(), err)
	}
	return NewFuncLit(lit, fType, fitp.Context()), nil
}

func evalBlockStmt(ctx *Interpreter, body *ir.BlockStmt) ([]ir.Element, bool, error) {
	var outs []ir.Element
	var stop bool
	for _, node := range body.List {
		var err error
		outs, stop, err = evalStmt(ctx, node)
		if err != nil {
			return nil, true, err
		}
		if stop {
			break
		}
	}
	return outs, stop, nil
}

func evalDeclStmt(fitp *Interpreter, stmt *ir.DeclStmt) error {
	frame := fitp.Context().CurrentFrame()
	for _, spec := range stmt.Decls {
		if spec.Call != nil {
			vals, _, err := evalCall(fitp, spec.Call.FuncCall())
			if err != nil {
				return err
			}
			if len(vals) != len(spec.Exprs) {
				return fmterr.InternalAt(fitp.File().FileSet(), spec.Src, "call returned %d values, want %d", len(vals), len(spec.Exprs))
			}
			for i, vr := range spec.Exprs {
				frame.Define(vr.VName, vals[i])
			}
			continue
		}
		vals := make([]ir.Element, len(spec.Exprs))
		for i, vr := range spec.Exprs {
			if vr.Val != nil {
				val, err := evalExpr(fitp, vr.Val)
				if err != nil {
					return err
				}
				vals[i] = val
				continue
			}
			cType, err := concretizeType(fitp, vr, vr.Type())
			if err != nil {
				return err
			}
			val, err := evalZero(fitp, vr, cType)
			if err != nil {
				return err
			}
			vals[i] = val
		}
		for i, vr := range spec.Exprs {
			frame.Define(vr.VName, vals[i])
		}
	}
	return nil
}

func evalStmt(fitp *Interpreter, node ir.Stmt) ([]ir.Element, bool, error) {
	switch nodeT := node.(type) {
	case *ir.AssignCallStmt:
		return nil, false, evalAssignCallStmt(fitp, nodeT)
	case *ir.AssignExprStmt:
		return nil, false, evalAssignExprStmt(fitp, nodeT)
	case *ir.DeclStmt:
		return nil, false, evalDeclStmt(fitp, nodeT)
	case *ir.UnrollStmt:
		return evalUnrollStmt(fitp, nodeT)
	case *ir.RangeStmt:
		return evalRangeStmt(fitp, nodeT)
	case *ir.IfStmt:
		return evalIfStmt(fitp, nodeT)
	case *ir.ReturnStmt:
		return evalReturnStmt(fitp, nodeT)
	case *ir.BlockStmt:
		return evalBlockStmt(fitp, nodeT)
	case *ir.ExprStmt:
		_, err := evalExpr(fitp, nodeT.X)
		return nil, false, err
	default:
		return nil, false, fmterr.Errorf(fitp.File().FileSet(), node.Node(), "cannot evaluate GX node: %T not supported", node)
	}
}

func evalRangeInteger[T gotype.Integer](fitp *Interpreter, cvt constants.ConverterT[T], x ir.Expr) (_ T, err error) {
	var xEl ir.Element
	xEl, err = evalExpr(fitp, x)
	if err != nil {
		return
	}
	var cstEl engine.ConstantElement
	cstEl, err = coreiface.Cast[engine.ConstantElement](xEl)
	if err != nil {
		return
	}
	return cvt.ConvertT(cstEl.Constant())
}

func evalRangeForLoopOverInteger[T gotype.Integer](fitp *Interpreter, stmt *ir.RangeStmt, cvt constants.ConverterT[T]) ([]ir.Element, bool, error) {
	indexType := ir.TypeFromKind(cvt.Kind)
	rangeVal, err := evalRangeInteger[T](fitp, cvt, stmt.X)
	if err != nil {
		return nil, true, err
	}
	fitp.Context().PushBlockFrame()
	defer fitp.Context().PopFrame()
	for i := T(0); i < T(rangeVal); i++ {
		iElement, err := elementFromInt(fitp, i, indexType)
		if err != nil {
			return nil, true, err
		}
		if err := set(fitp, stmt.Src.Tok, stmt.Key, iElement); err != nil {
			return nil, false, err
		}
		element, stop, err := evalBlockStmt(fitp, stmt.Body)
		if stop || err != nil {
			return element, stop, err
		}
	}
	return nil, false, nil
}

func evalRangeStmtInteger(fitp *Interpreter, stmt *ir.RangeStmt, xKind irkind.Kind) ([]ir.Element, bool, error) {
	switch xKind {
	case irkind.Int:
		return evalRangeForLoopOverInteger[int](fitp, stmt, constants.CInt)
	default:
		return nil, true, fmterr.Errorf(fitp.File().FileSet(), stmt.Node(), "cannot range over %s", xKind.String())
	}
}

func evalRangeStmtForLoopOverArray[T gotype.ScalarNotComplex](fitp *Interpreter, stmt *ir.RangeStmt, array elements.ArraySlicer, arrayShape shapes.Shape, cvt constants.ConverterT[T]) ([]ir.Element, bool, error) {
	indexType := ir.TypeFromKind(cvt.Kind)
	var valueType ir.Type
	if stmt.Value != nil {
		var err error
		valueType, err = concretizeType(fitp, stmt.Value, stmt.Value.Type())
		if err != nil {
			return nil, false, err
		}
	}
	for i := 0; i < arrayShape.Dimensions[0]; i++ {
		iElement, err := elementFromInt(fitp, i, indexType)
		if err != nil {
			return nil, false, err
		}
		if err := set(fitp, stmt.Src.Tok, stmt.Key, iElement); err != nil {
			return nil, false, err
		}
		if stmt.Value != nil {
			elementI, err := array.SliceArray(fitp.env, stmt.X, iElement, valueType)
			if err != nil {
				return nil, false, err
			}
			dims, err := dimsAsElements(fitp, arrayShape.Dimensions[1:])
			if err != nil {
				return nil, false, err
			}
			reshapedElement, err := elementI.Reshape(fitp.env, stmt.X, dims, valueType)
			if err != nil {
				return nil, false, err
			}
			if err := set(fitp, stmt.Src.Tok, stmt.Value, reshapedElement); err != nil {
				return nil, false, err
			}
		}
		outs, stop, err := evalBlockStmt(fitp, stmt.Body)
		if stop || err != nil {
			return outs, stop, err
		}
	}
	return nil, false, nil
}

func evalRangeStmtArray(fitp *Interpreter, stmt *ir.RangeStmt) ([]ir.Element, bool, error) {
	x, err := evalExpr(fitp, stmt.X)
	if err != nil {
		return nil, false, err
	}
	array, err := cast.To[elements.ArraySlicer](x)
	if err != nil {
		return nil, false, fmterr.Error(fitp.File().FileSet(), stmt.Node(), err)
	}
	arrayShape, err := elements.ShapeFromElement(array)
	if err != nil {
		return nil, false, fmterr.Error(fitp.File().FileSet(), stmt.Node(), err)
	}
	keyKind := stmt.Key.Type().Kind()
	switch keyKind {
	case irkind.Int:
		return evalRangeStmtForLoopOverArray[int](fitp, stmt, array, arrayShape, constants.CInt)
	default:
		return nil, true, fmterr.InternalAt(fitp.File().FileSet(), stmt.Node(), "cannot range over array with index type %s: not supported", keyKind.String())
	}
}

func evalRangeStmtForLoopOverSlice[T gotype.ScalarNotComplex](fitp *Interpreter, stmt *ir.RangeStmt, slice *elements.Slice, cvt constants.ConverterT[T]) ([]ir.Element, bool, error) {
	indexType := ir.TypeFromKind(cvt.Kind)
	for i, el := range slice.Elements() {
		iElement, err := elementFromInt(fitp, i, indexType)
		if err != nil {
			return nil, false, err
		}
		if err := set(fitp, stmt.Src.Tok, stmt.Key, iElement); err != nil {
			return nil, false, err
		}
		if stmt.Value != nil {
			if err := set(fitp, stmt.Src.Tok, stmt.Value, el); err != nil {
				return nil, false, err
			}
		}
		outs, stop, err := evalBlockStmt(fitp, stmt.Body)
		if stop || err != nil {
			return outs, stop, err
		}
	}
	return nil, false, nil
}

func evalRangeStmtSlice(fitp *Interpreter, stmt *ir.RangeStmt) ([]ir.Element, bool, error) {
	x, err := evalExpr(fitp, stmt.X)
	if err != nil {
		return nil, false, err
	}
	slice, err := coreiface.CastIfDef[*elements.Slice](x)
	if err != nil {
		return nil, false, err
	}
	keyKind := stmt.Key.Type().Kind()
	switch keyKind {
	case irkind.Int:
		return evalRangeStmtForLoopOverSlice[int](fitp, stmt, slice, constants.CInt)
	default:
		return nil, true, fmterr.InternalAt(fitp.File().FileSet(), stmt.Node(), "cannot range over %s", keyKind.String())
	}
}

func evalUnrollStmt(fitp *Interpreter, stmt *ir.UnrollStmt) ([]ir.Element, bool, error) {
	var stop bool
	var err error
	for _, body := range stmt.Bodies {
		fitp.Context().PushBlockFrame()
		defer fitp.Context().PopFrame()
		_, stop, err := evalBlockStmt(fitp, body)
		if stop || err != nil {
			break
		}
	}
	return nil, stop, err
}

func evalRangeStmt(fitp *Interpreter, stmt *ir.RangeStmt) ([]ir.Element, bool, error) {
	xType, err := concretizeType(fitp, stmt.X, stmt.X.Type())
	if err != nil {
		return nil, true, err
	}
	kind := xType.Kind()
	if irkind.IsInteger(kind) {
		return evalRangeStmtInteger(fitp, stmt, kind)
	}
	if kind == irkind.Array {
		return evalRangeStmtArray(fitp, stmt)
	}
	if kind == irkind.Slice {
		return evalRangeStmtSlice(fitp, stmt)
	}
	return nil, true, errors.Errorf("cannot range over %s", kind.String())
}

func evalIfStmt(fitp *Interpreter, stmt *ir.IfStmt) ([]ir.Element, bool, error) {
	fitp.Context().PushBlockFrame()
	defer fitp.Context().PopFrame()

	if stmt.Init != nil {
		if _, _, err := evalStmt(fitp, stmt.Init); err != nil {
			return nil, true, err
		}
	}
	condEl, err := evalExpr(fitp, stmt.Cond)
	if err != nil {
		return nil, false, err
	}
	condValue, err := fitp.engine().EvalCond(fitp, condEl)
	if err != nil {
		if undef.Is(err) {
			return nil, true, err
		}
		return nil, true, fmterr.Error(fitp.File().FileSet(), stmt.Cond.Node(), err)
	}
	if condValue {
		return evalBlockStmt(fitp, stmt.Body)
	}
	if stmt.Else == nil {
		return nil, false, nil
	}
	return evalStmt(fitp, stmt.Else)
}

func evalAssignExprStmt(fitp *Interpreter, stmt *ir.AssignExprStmt) error {
	for _, asg := range stmt.List {
		cNode, err := evalExpr(fitp, asg.X)
		if err != nil {
			return err
		}
		if cNode == nil {
			continue
		}
		if err := set(fitp, stmt.Src.Tok, asg.Storage, cNode); err != nil {
			return err
		}
	}
	return nil
}

func evalAssignCallStmt(fitp *Interpreter, stmt *ir.AssignCallStmt) error {
	nodes, _, err := evalCall(fitp, stmt.Call.FuncCall())
	if err != nil {
		return err
	}
	for i, dest := range stmt.List {
		node := nodes[i]
		if node == nil {
			continue
		}
		if err := set(fitp, stmt.Src.Tok, dest.Storage, node); err != nil {
			return err
		}
	}
	return nil
}

func unpackIfTuple(el ir.Element) []ir.Element {
	tpl, ok := el.(*elements.Tuple)
	if !ok {
		return []ir.Element{el}
	}
	return tpl.Elements()
}

func evalReturnStmt(fitp *Interpreter, ret *ir.ReturnStmt) ([]ir.Element, bool, error) {
	if len(ret.Results) == 0 {
		// Naked return.
		fields := fitp.Context().CurrentFunc().FuncType().Results.Fields()
		nodes := make([]ir.Element, len(fields))
		fr := fitp.Context().CurrentFrame()
		for i, field := range fields {
			var err error
			nodes[i], err = fr.Find(field.Name)
			if err != nil {
				return nil, false, err
			}
		}
		return nodes, true, nil
	}
	var returns []ir.Element
	for _, expr := range ret.Results {
		exprI, err := evalExpr(fitp, expr)
		if err != nil {
			return nil, false, err
		}
		returns = append(returns, unpackIfTuple(exprI)...)
	}
	return returns, true, nil
}

// concretizeCastOrig resolves the source type and shape of a cast expression,
// returning undef.Err() when the source depends on an unbound generic type parameter.
func concretizeCastOrig(fitp *Interpreter, expr ir.TypeCastExpr) (ir.Type, ir.ArrayRank, ir.Type, error) {
	origType, err := concretizeType(fitp, expr.Orig(), expr.Orig().Type())
	if err != nil {
		return nil, nil, nil, err
	}
	if _, ok := origType.(*ir.GenericTypeParam); ok {
		return nil, nil, nil, undef.Err()
	}
	origRank, origDType := ir.Shape(origType)
	if _, ok := origDType.(*ir.GenericTypeParam); ok {
		return nil, nil, nil, undef.Err()
	}
	return origType, origRank, origDType, nil
}

func evalCastToScalarExpr(fitp *Interpreter, expr ir.TypeCastExpr, x engine.NumericalElement, targetType ir.ArrayType) (ir.Element, error) {
	if _, ok := targetType.DataType().(*ir.GenericTypeParam); ok {
		return nil, undef.Err()
	}
	_, origRank, _, err := concretizeCastOrig(fitp, expr)
	if err != nil {
		return nil, err
	}
	if origRank != nil && origRank.IsAtomic() {
		return x.Cast(fitp.env, expr, targetType)
	}
	xShape, err := elements.ShapeFromElement(x)
	if err != nil {
		return nil, fmterr.Error(fitp.File().FileSet(), expr.Node(), err)
	}
	if len(xShape.Dimensions) > 0 {
		if xShape.DType == targetType.DataType().Kind().DType() {
			return x.Reshape(fitp.env, expr, nil, targetType)
		}
		x, err = x.Reshape(fitp.env, expr, nil, ir.TypeFromKind(irkind.Kind(xShape.DType)))
		if err != nil {
			return nil, err
		}
	}
	return x.Cast(fitp.env, expr, targetType)
}

func evalArrayAxis(fitp *Interpreter, src ir.Node, axLen ir.AxisLengths) ([]engine.NumericalElement, error) {
	el, err := evalExpr(fitp, axLen.AsExpr())
	if err != nil {
		return nil, err
	}
	under, err := coreiface.Underlying(el)
	if err != nil {
		return nil, err
	}
	switch elT := under.(type) {
	case engine.NumericalElement:
		return []engine.NumericalElement{elT}, nil
	case *elements.Slice:
		return coreiface.MapSlice[engine.NumericalElement](elements.ToNumericalElement, elT.Elements())
	case *elements.Tuple:
		return coreiface.MapSlice[engine.NumericalElement](elements.ToNumericalElement, elT.Elements())
	default:
		return nil, errors.Errorf("cannot convert %T to an axis length: not supported", elT)
	}
}

func evalArrayAxes(fitp *Interpreter, src ir.Node, typ ir.ArrayType) ([]engine.NumericalElement, error) {
	var axes []engine.NumericalElement
	for _, axLen := range typ.Rank().Axes() {
		axis, err := evalArrayAxis(fitp, src, axLen)
		if err != nil {
			return nil, err
		}
		axes = append(axes, axis...)
	}
	return axes, nil
}

func evalCastAtomToArrayExpr(fitp *Interpreter, expr ir.TypeCastExpr, x engine.NumericalElement, axes []engine.NumericalElement, targetType ir.ArrayType) (ir.Element, error) {
	arrayOps := fitp.engine()
	shapeOfOnes := make([]engine.NumericalElement, len(axes))
	for i := range axes {
		var err error
		shapeOfOnes[i], err = arrayOps.ElementFromHostValue(fitp.env.ExprEval(), numbers.OneInt())
		if err != nil {
			return nil, err
		}
	}
	reshaped, err := x.Reshape(fitp.env, expr, shapeOfOnes, targetType)
	if err != nil {
		return nil, err
	}
	return arrayOps.BroadcastInDim(fitp, expr, reshaped, axes, targetType)
}

func evalCastToArrayExpr(fitp *Interpreter, expr ir.TypeCastExpr, x engine.NumericalElement, targetType ir.ArrayType) (ir.Element, error) {
	origType, origRank, xDType, err := concretizeCastOrig(fitp, expr)
	if err != nil {
		return nil, err
	}
	if origRank == nil {
		return nil, fmterr.Errorf(fitp.File().FileSet(), expr.Node(), "cannot cast %T to %s", origType, reflect.TypeFor[ir.ArrayType]().Name())
	}
	targetDType := targetType.DataType()
	if xDType.Kind() != targetDType.Kind() {
		castType := targetDType
		if !origRank.IsAtomic() {
			castType = ir.NewArrayType(expr.Expr(), targetDType, origRank)
		}
		x, err = x.Cast(fitp.env, expr, castType)
		if err != nil {
			return nil, fmterr.Errorf(fitp.File().FileSet(), expr.Node(), "cannot cast expression %q to %s: %w", expr.SourceString(fitp.File()), targetDType, err)
		}
	}
	axes, err := evalArrayAxes(fitp, expr, targetType)
	if err != nil {
		return nil, err
	}
	if origRank.IsAtomic() {
		return evalCastAtomToArrayExpr(fitp, expr, x, axes, targetType)
	}
	reshape, err := x.Reshape(fitp.env, expr, axes, targetType)
	if err != nil {
		return nil, fmterr.Error(fitp.File().FileSet(), expr.Node(), err)
	}
	return reshape, nil
}

func wrapIfNamed(cType ir.Type, el ir.Element) ir.Element {
	nType, ok := cType.(*ir.NamedType)
	if !ok {
		return el
	}
	return elements.NewNamedType(nType, el)
}

func evalCastExprTo(fitp *Interpreter, expr ir.TypeCastExpr, target ir.Type, x ir.Element) (ir.Element, error) {
	if targetT, ok := target.(*ir.NamedType); ok {
		if _, isSlice := ir.Underlying(targetT).(*ir.SliceType); isSlice {
			under, err := coreiface.Underlying(x)
			if err != nil {
				return nil, err
			}
			return elements.WrapNamedType(targetT, under), nil
		}
		if named, ok := ir.BareValue(x).(engine.NamedType); ok {
			eq, err := targetT.Equal(fitp, named.Type())
			if err != nil {
				return nil, err
			}
			if eq {
				return named, nil
			}
		}
		return elements.NewNamedType(targetT, x), nil
	}
	if _, ok := target.(*ir.SliceType); ok {
		return coreiface.Underlying(x)
	}
	if _, ok := target.(*ir.GenericTypeParam); ok {
		return nil, undef.Err()
	}
	arrayType, ok := target.(ir.ArrayType)
	if !ok {
		return nil, fmterr.Errorf(fitp.File().FileSet(), expr.Node(), "cast to %s not supported", target.ReferString(fitp.File()))
	}
	xNum, err := elements.ToNumericalElement(x)
	if err != nil {
		return nil, err
	}
	if arrayType.Rank().IsAtomic() {
		return evalCastToScalarExpr(fitp, expr, xNum, arrayType)
	}
	return evalCastToArrayExpr(fitp, expr, xNum, arrayType)

}

func evalCastExpr(fitp *Interpreter, expr ir.TypeCastExpr) (ir.Element, error) {
	x, err := evalExpr(fitp, expr.Orig())
	if err != nil {
		return nil, err
	}
	target, err := concretizeType(fitp, expr, expr.Type())
	if err != nil {
		return nil, err
	}
	return evalCastExprTo(fitp, expr, target, x)
}

func evalUnaryExpression(fitp *Interpreter, expr *ir.UnaryExpr) (ir.Element, error) {
	x, err := evalNumExpr(fitp, expr.X)
	if err != nil {
		return nil, err
	}
	cType, err := concretizeType(fitp, expr, expr.Type())
	if err != nil {
		return nil, err
	}
	el, err := x.UnaryOp(fitp.env, expr, cType)
	if err != nil {
		return nil, err
	}
	return wrapIfNamed(cType, el), nil
}

func evalBinaryExpression(fitp *Interpreter, expr *ir.BinaryExpr) (ir.Element, error) {
	x, err := evalNumExpr(fitp, expr.X)
	if err != nil {
		return nil, err
	}
	y, err := evalNumExpr(fitp, expr.Y)
	if err != nil {
		return nil, err
	}
	cType, err := concretizeType(fitp, expr, expr.Typ)
	if err != nil {
		return nil, err
	}
	el, err := x.BinaryOp(fitp.env, expr, y, cType)
	if err != nil {
		return nil, err
	}
	return wrapIfNamed(cType, el), nil
}

func evalCompositeLiteral(fitp *Interpreter, expr *ir.StructLitExpr) (ir.Element, error) {
	cType, err := concretizeType(fitp, expr, expr.Typ)
	if err != nil {
		return nil, err
	}
	if _, ok := expr.Typ.(*ir.GenericTypeParam); ok {
		return evalZero(fitp, expr, cType)
	}
	if structType, ok := ir.Underlying(cType).(*ir.StructType); ok {
		return evalCompositeStructLiteral(fitp, expr, cType, structType)
	}
	return nil, fmterr.Errorf(fitp.File().FileSet(), expr.Node(), "composite literal of type %s:%T not supported", cType.ReferString(fitp.File()), cType)
}

// evalZero evaluates the zero value of a concretized type (returning a zero
// element when cType is an unbound generic type parameter).
func evalZero(fitp *Interpreter, node ir.Node, cType ir.Type) (ir.Element, error) {
	if _, isParam := cType.(*ir.GenericTypeParam); isParam {
		return elements.NewZero(cType)
	}
	zeroer, err := cast.To[ir.Zeroer](cType)
	if err != nil {
		return nil, err
	}
	zero := zeroer.Zero()
	if zero == nil {
		return nil, fmterr.Errorf(fitp.File().FileSet(), node.Node(), "type %s has no zero value", cType.ReferString(fitp.File()))
	}
	return evalExpr(fitp, zero)
}

func evalCompositeStructLiteral(fitp *Interpreter, expr *ir.StructLitExpr, cType ir.Type, structType *ir.StructType) (ir.Element, error) {
	fields := make(map[string]ir.Element, structType.NumFields())
	for _, fieldLit := range expr.Elts {
		valX := fieldLit.X
		if valX == nil {
			// No expression for the field:
			// build a zero expression from the concrete field type, then evaluate it.
			fieldType, err := concretizeType(fitp, fieldLit, fieldLit.Type())
			if err != nil {
				return nil, err
			}
			zeroer, err := cast.To[ir.Zeroer](fieldType)
			if err != nil {
				return nil, err
			}
			valX = zeroer.Zero()
			if valX == nil {
				return nil, fmterr.Errorf(fitp.File().FileSet(), fieldLit.Node(), "type %s has no zero value", fieldType.ReferString(fitp.File()))
			}
		}
		node, err := evalExpr(fitp, valX)
		if err != nil {
			return nil, err
		}
		fields[fieldLit.Field.Name.Name] = node
	}
	strct, err := elements.NewStruct(structType, fields)
	if err != nil {
		return nil, err
	}
	nType, ok := cType.(*ir.NamedType)
	if !ok {
		return strct, nil
	}
	return elements.NewNamedType(nType, strct), nil
}

func evalOptionalNumExpr(fitp *Interpreter, expr ir.Expr) (engine.NumericalElement, error) {
	if expr == nil {
		return nil, nil
	}
	return evalNumExpr(fitp, expr)
}

func evalSliceExpr(fitp *Interpreter, expr *ir.SliceExpr) (ir.Element, error) {
	el, err := evalExpr(fitp, expr.X)
	if err != nil {
		return nil, err
	}
	if len(expr.Axes) == 0 {
		return nil, fmterr.InternalAt(fitp.File().FileSet(), expr.Node(), "slice expression %s has no axes", expr.SourceString(nil))
	}
	axes := make([]engine.SliceAxis, len(expr.Axes))
	for i, ax := range expr.Axes {
		axes[i].Low, err = evalOptionalNumExpr(fitp, ax.Low)
		if err != nil {
			return nil, err
		}
		axes[i].High, err = evalOptionalNumExpr(fitp, ax.High)
		if err != nil {
			return nil, err
		}
		axes[i].Stride, err = evalOptionalNumExpr(fitp, ax.Stride)
		if err != nil {
			return nil, err
		}
	}
	typ, err := concretizeType(fitp, expr, expr.Type())
	if err != nil {
		return nil, err
	}
	return elements.SliceElement(fitp.env, expr, el, axes, typ)
}

func evalSliceLiteral(fitp *Interpreter, expr *ir.SliceLitExpr) (ir.Element, error) {
	cType, err := concretizeType(fitp, expr, expr.Type())
	if err != nil {
		return nil, err
	}
	els := make([]ir.Element, len(expr.Elts))
	for i, expr := range expr.Elts {
		elt, err := evalExpr(fitp, expr)
		if err != nil {
			return nil, err
		}
		els[i] = elt
	}
	return elements.NewSlice(cType, els)
}

func evalNilCastExpr(fitp *Interpreter, expr *ir.NilCastExpr) (ir.Element, error) {
	cType, err := concretizeType(fitp, expr, expr.Type())
	if err != nil {
		return nil, err
	}
	return elements.NewNil(expr, cType), nil
}

// evalExpr evaluates an expression within the Context.
func evalExpr(fitp *Interpreter, expr ir.Expr) (_ ir.Element, err error) {
	if expr == nil {
		return nil, errors.Errorf("cannot evaluate a nil expression")
	}
	switch exprT := expr.(type) {
	case *ir.ArrayLitExpr:
		return evalArrayLiteral(fitp, exprT)
	case *ir.NilCastExpr:
		return evalNilCastExpr(fitp, exprT)
	case *ir.NumberCastExpr:
		return evalNumberCastExpr(fitp, exprT)
	case *ir.SliceLitExpr:
		return evalSliceLiteral(fitp, exprT)
	case *ir.SliceExpr:
		return evalSliceExpr(fitp, exprT)
	case *ir.StructLitExpr:
		return evalCompositeLiteral(fitp, exprT)
	case *ir.CastExpr:
		return evalCastExpr(fitp, exprT)
	case *ir.TypeAssertExpr:
		return evalCastExpr(fitp, exprT)
	case *ir.FuncCallExpr:
		return evalCallExpr(fitp, exprT)
	case *ir.UnaryExpr:
		return evalUnaryExpression(fitp, exprT)
	case *ir.UnpackExpr:
		return evalUnpackExpr(fitp, exprT)
	case *ir.ParenExpr:
		return evalExpr(fitp, exprT.X)
	case *ir.BinaryExpr:
		return evalBinaryExpression(fitp, exprT)
	case *ir.Ident:
		return evalIdent(fitp, exprT)
	case *ir.SelectorExpr:
		return evalSelectorExpr(fitp, exprT)
	case *ir.FuncLit:
		return evalFuncLit(fitp, exprT)
	case *ir.MacroCallExpr:
		return evalMacroCallExpr(fitp, exprT)
	case *ir.IndexExpr:
		return evalIndexExpr(fitp, exprT)
	case *ir.EinsumExpr:
		return evalEinsumExpr(fitp, exprT)
	case *ir.StringLiteral:
		return elements.NewStringFromLit(exprT)
	case *ir.SpecTypeExpr:
		return evalExpr(fitp, exprT.X)
	case *ir.PackageRef:
		return fitp.Context().CurrentFrame().Find(exprT.X.Src)
	case *ir.FuncValExpr:
		return evalExpr(fitp, exprT.X())
	case *ir.TypeValExpr:
		return evalTypeValExpr(fitp, exprT)
	case *ir.ImportEmbedded:
		return fitp.Context().Core().ImportPackage(exprT.Package.Path(), nil)
	default:
		return nil, fmterr.Errorf(fitp.File().FileSet(), expr.Node(), "cannot evaluate GX expression: %T not supported", expr)
	}
}

func evalMacroRecv(fitp *Interpreter, expr *ir.MacroCallExpr) (*engine.Receiver, error) {
	ftype := expr.F.FuncType()
	recvField := ftype.ReceiverField()
	if recvField == nil {
		return nil, nil
	}
	if expr.Recv == nil {
		return nil, fmterr.InternalAt(fitp.File().FileSet(), expr.Node(), "macro-generated function %s has a receiver but no expression to evaluate that receiver", expr.F.ReferString(fitp.File()))
	}
	recv, err := evalExpr(fitp, expr.Recv)
	if err != nil {
		return nil, err
	}
	named, err := cast.To[engine.NamedType](ir.BareValue(recv))
	if err != nil {
		return nil, err
	}
	return &engine.Receiver{
		Ident:   recvField.Name,
		Element: named,
	}, nil
}

func evalMacroCallExpr(fitp *Interpreter, expr *ir.MacroCallExpr) (ir.Element, error) {
	recv, err := evalMacroRecv(fitp, expr)
	if err != nil {
		return nil, err
	}
	return elements.NewFunc(expr.F, recv), nil
}

func evalUnpackExpr(fitp *Interpreter, expr *ir.UnpackExpr) (ir.Element, error) {
	x, err := evalExpr(fitp, expr.X)
	if err != nil {
		return nil, err
	}
	unpacker, err := cast.To[elements.Unpacker](x)
	if err != nil {
		return nil, err
	}
	return unpacker.Unpack(fitp)
}

// evalTypeValExpr returns an element encapsulating the concrete type referenced by expr.
func evalTypeValExpr(fitp *Interpreter, expr *ir.TypeValExpr) (ir.Element, error) {
	cType, err := concretizeType(fitp, expr, expr.Val())
	if err != nil {
		return nil, err
	}
	return elements.NewGenType(cType), nil
}

func evalIdent(fitp *Interpreter, ref *ir.Ident) (ir.Element, error) {
	if ref.Src == nil {
		return ref.Stor, nil
	}
	return fitp.Context().CurrentFrame().Find(ref.Src)
}

func evalNumExpr(fitp *Interpreter, expr ir.Expr) (engine.NumericalElement, error) {
	el, err := evalExpr(fitp, expr)
	if err != nil {
		return nil, err
	}
	return elements.ToNumericalElement(el)
}

func evalNumberCastExpr(fitp *Interpreter, expr *ir.NumberCastExpr) (ir.Element, error) {
	n, err := fitp.evalNumberExpr(expr.X)
	if err != nil {
		return nil, err
	}
	cType, err := concretizeType(fitp, expr, expr.Typ)
	if err != nil {
		return nil, err
	}
	el, err := fitp.engine().ElementFromHostValue(fitp.env.ExprEval(), n.Cast(cType))
	if err != nil {
		return nil, err
	}
	return wrapIfNamed(cType, el), nil
}

func evalSelectorExpr(fitp *Interpreter, ref *ir.SelectorExpr) (ir.Element, error) {
	node, err := evalExpr(fitp, ref.X)
	if err != nil {
		return nil, err
	}
	slt, err := cast.To[engine.Selector](node)
	if err != nil {
		return nil, err
	}
	return slt.Select(fitp.env, ref)
}

func evalIndexExpr(fitp *Interpreter, indexExpr *ir.IndexExpr) (ir.Element, error) {
	x, err := evalExpr(fitp, indexExpr.X)
	if err != nil {
		return nil, err
	}
	xUnder, err := coreiface.Underlying(x)
	if err != nil {
		return nil, err
	}
	index, err := evalExpr(fitp, indexExpr.Index)
	if err != nil {
		return nil, err
	}
	indexUnder, err := coreiface.Underlying(index)
	if err != nil {
		return nil, err
	}
	typ, err := concretizeType(fitp, indexExpr, indexExpr.Typ)
	if err != nil {
		return nil, err
	}
	switch indexT := indexUnder.(type) {
	case engine.NumericalElement:
		slicer, err := cast.To[engine.Slicer](xUnder)
		if err != nil {
			return nil, err
		}
		return slicer.SliceAt(fitp.env, indexExpr, indexT, typ)
	case elements.FieldPath:
		return indexT.FollowOn(xUnder, typ)
	default:
		return nil, fmterr.Errorf(fitp.File().FileSet(), indexExpr.Node(), "index %T not supported", indexT)
	}
}

func evalEinsumExpr(fitp *Interpreter, ref *ir.EinsumExpr) (ir.Element, error) {
	x, err := evalNumExpr(fitp, ref.X)
	if err != nil {
		return nil, err
	}
	y, err := evalNumExpr(fitp, ref.Y)
	if err != nil {
		return nil, err
	}
	cType, err := concretizeType(fitp, ref, ref.Typ)
	if err != nil {
		return nil, err
	}
	return fitp.engine().Einsum(fitp, ref, x, y, cType)
}

func evalCallee(fitp *Interpreter, callee ir.Callee) (engine.Func, []ir.Element, error) {
	switch calleeT := callee.(type) {
	case *ir.FuncValExpr:
		fnNode, err := evalExpr(fitp, calleeT.X())
		if err != nil {
			return nil, nil, err
		}
		fn, ok := fnNode.(engine.Func)
		if !ok {
			return nil, nil, fmterr.Errorf(fitp.File().FileSet(), callee.Node(), "%T is not callable", fnNode)
		}
		tpArgs, err := evalGenericValues(fitp, calleeT.FuncType().GenParams.Values)
		if err != nil {
			return nil, nil, err
		}
		return fn, tpArgs, nil
	case *ir.MacroCallExpr:
		return elements.NewFunc(calleeT.Func(), nil), nil, nil
	}
	return nil, nil, errors.Errorf("callee type %T not supported", callee)
}

func evalCallExpr(fitp *Interpreter, expr *ir.FuncCallExpr) (ir.Element, error) {
	outs, ftype, err := evalCall(fitp, expr)
	if err != nil {
		return nil, err
	}
	switch len(outs) {
	case 0:
		return nil, nil
	case 1:
		return outs[0], nil
	default:
		tupleType, err := cast.To[*ir.TupleType](ftype.Results.Type())
		if err != nil {
			return nil, err
		}
		return elements.NewTuple(tupleType, outs)
	}
}

func evalGenericValues(fitp *Interpreter, genVals []ir.GenericValue) ([]ir.Element, error) {
	tpArgs := make([]ir.Element, len(genVals))
	for i, expr := range genVals {
		if expr == nil {
			continue
		}
		var err error
		tpArgs[i], err = fitp.compEvalExpr(expr.Value())
		if err != nil {
			return nil, err
		}
	}
	return tpArgs, nil
}

func evalCall(fitp *Interpreter, expr *ir.FuncCallExpr) ([]ir.Element, *ir.FuncType, error) {
	callee, genArgs, err := evalCallee(fitp, expr.Callee)
	if err != nil {
		return nil, nil, err
	}
	ftype, err := concrete.FuncType(fitp.compEval(), expr.Callee.FuncType())
	if err != nil {
		return nil, nil, fmterr.Error(fitp.File().FileSet(), expr.Node(), err)
	}
	var args, varargs []ir.Element
	// Evaluate the arguments to pass to the function.
	for i, arg := range expr.Args {
		el, err := evalExpr(fitp, arg)
		if err != nil {
			return nil, nil, err
		}
		if tuple, isTuple := el.(*elements.Tuple); isTuple {
			// Expanding the last argument: add all the elements and we are done.
			varargs = append(varargs, tuple.Elements()...)
			break
		}
		if _, isVarArgs := ftype.ArgIndexToParamField(i); isVarArgs {
			// Vararg argument: add it to the list, process to the next one.
			varargs = append(varargs, el)
			continue
		}
		// Nothing special: update the list of arguments.
		args = append(args, el)
	}
	if ftype.VarArgs != nil {
		varargsSlice, err := elements.NewSlice(ftype.VarArgs.Typ, varargs)
		if err != nil {
			return nil, nil, err
		}
		args = append(args, varargsSlice)
	}
	outs, err := callee.Call(fitp.env, expr, ftype, genArgs, args)
	return outs, ftype, err
}

func set(fitp *Interpreter, tok token.Token, dest ir.Storage, value ir.Element) error {
	ctx := fitp.Context()
	switch destT := dest.(type) {
	case *ir.LocalVarStorage:
		if !ir.ValidIdent(destT.Src) {
			return nil
		}
		if tok == token.ILLEGAL {
			return nil
		}
		if tok == token.DEFINE {
			ctx.CurrentFrame().Define(destT.Src, value)
			return nil
		}
		return ctx.CurrentFrame().Assign(destT.Src.Name, value)
	case *ir.StructFieldStorage:
		receiver, err := evalExpr(fitp, destT.Sel.X)
		if err != nil {
			return err
		}
		under, err := coreiface.Underlying(receiver)
		if err != nil {
			return err
		}
		strt, ok := under.(*elements.Struct)
		if !ok {
			return fmterr.Errorf(fitp.File().FileSet(), dest.Node(), "cannot convert %T to %T", receiver, strt)
		}
		strt.SetField(destT.Sel.Src.Sel.Name, value)
		return nil
	case *ir.FieldStorage:
		return ctx.CurrentFrame().Assign(destT.Field.Name.Name, value)
	case *ir.AssignExpr:
		return ctx.CurrentFrame().Assign(destT.NameDef().Name, value)
	case *ir.AssignCallResult:
		return ctx.CurrentFrame().Assign(destT.NameDef().Name, value)
	case *ir.VarExpr:
		if !ir.ValidIdent(destT.VName) {
			return nil
		}
		return ctx.CurrentFrame().Assign(destT.VName.Name, value)
	case *ir.IndexStorage:
		receiver, err := evalExpr(fitp, destT.Index.X)
		if err != nil {
			return err
		}
		slice, err := coreiface.CastIfDef[coreiface.IndexSetter](receiver)
		if err != nil {
			return err
		}
		index, err := evalExpr(fitp, destT.Index.Index)
		if err != nil {
			return err
		}
		return slice.SetAt(index, value)
	default:
		return fmterr.Errorf(fitp.File().FileSet(), dest.Node(), "cannot assign %v to %T: not supported", value, destT)
	}
}

func dimsAsElements(fitp *Interpreter, dims []int) ([]engine.NumericalElement, error) {
	els := make([]engine.NumericalElement, len(dims))
	for i, di := range dims {
		var err error
		els[i], err = elementFromInt(fitp, di, ir.IntType())
		if err != nil {
			return nil, err
		}
	}
	return els, nil
}
