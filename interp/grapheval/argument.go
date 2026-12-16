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

package grapheval

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/internal/tracer/processor"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	argFetcher interface {
		LastValue(*togo.FuncInputs) (any, error)
	}

	parameterFetcher struct {
		paramIndex int
	}

	receiverFetcher struct{}
)

func (f parameterFetcher) LastValue(in *togo.FuncInputs) (any, error) {
	return in.Args[f.paramIndex], nil
}

func (f receiverFetcher) LastValue(in *togo.FuncInputs) (any, error) {
	return in.Receiver, nil
}

type inputVisitor struct {
	ao    *Ops
	fType *ir.FuncType
	file  *ir.File
}

var _ hostio.InputConverter = (*inputVisitor)(nil)

func newInputVisitor(ev *Ops, fType *ir.FuncType, file *ir.File) *inputVisitor {
	return &inputVisitor{ao: ev, fType: fType, file: file}
}

// ElementFromReceiverValue converts a function receiver value into an element.
func (vis *inputVisitor) ElementFromReceiverValue(ev ir.Evaluator, field *ir.Field, val hostio.Value) (ir.Element, error) {
	typ, err := concrete.Concrete(ev, field.Type())
	if err != nil {
		return nil, err
	}
	return vis.newRootArg(field, typ, receiverFetcher{}, val)
}

// ElementFromArgValue converts a function argument value into an element.
func (vis *inputVisitor) ElementFromArgValue(ev ir.Evaluator, field *ir.Field, index int, val hostio.Value) (ir.Element, error) {
	if slices.Contains(vis.fType.GenParams.Fields.Fields(), field) {
		return vis.ao.convertToElement(ev, field, val)
	}
	typ, err := concrete.Concrete(ev, field.Type())
	if err != nil {
		return nil, err
	}
	return vis.newRootArg(field, typ, parameterFetcher{paramIndex: index}, val)
}

// ArgGX represents a GX argument.
func (vis *inputVisitor) visitArg(field *ir.Field, index int, proxy ir.Element) (ir.Element, error) {
	return vis.newRootArg(field, field.Type(), parameterFetcher{paramIndex: index}, proxy)
}

type (
	parentArgument interface {
		togo.RuntimeValue
		Name() string
		Ops() *Ops
	}

	// rootArgument is an argument passed to the GX interpreter from the host language.
	rootArgument struct {
		argFetcher
		vis  *inputVisitor
		name string
		typ  ir.Type
	}
)

var _ parentArgument = (*rootArgument)(nil)

func (vis *inputVisitor) newRootArg(field *ir.Field, typ ir.Type, fetcher argFetcher, proxy ir.Element) (ir.Element, error) {
	var name string
	if field.Name != nil {
		name = field.Name.Name
	}
	n := &rootArgument{
		vis:        vis,
		argFetcher: fetcher,
		name:       name,
		typ:        typ,
	}
	return vis.newArg(n, typ, proxy)
}

func (a *rootArgument) Name() string {
	return a.name
}

func (a *rootArgument) Type() ir.Type {
	return a.typ
}

func (a *rootArgument) Ops() *Ops {
	return a.vis.ao
}

func (vis *inputVisitor) newArg(parent parentArgument, typ ir.Type, proxy ir.Element) (ir.Element, error) {
	if gt, ok := proxy.(*elements.GenericType); ok {
		return nil, hostio.InputTypeError(parent.Name(), typ, gt)
	}
	if proxy.Type().Kind() == irkind.Unknown {
		if checkIsConcrete(typ) == nil {
			node, err := cast.To[materialise.Node](proxy)
			if err != nil {
				return nil, err
			}
			return NewBackendNode(vis.ao, typ, node.Value())
		}
		return proxy, nil
	}
	switch typT := typ.(type) {
	case *ir.NamedType:
		return vis.newNamedTypeArgument(parent, typT, proxy)
	case *ir.StructType:
		return vis.newStructArgument(parent, typT, proxy)
	case *ir.SliceType:
		return vis.newSliceArgument(parent, typT, proxy)
	case ir.ArrayType:
		sh, err := shapeFromElement(proxy)
		if err != nil {
			return nil, err
		}
		return vis.newArrayArgument(parent, typT, sh)
	default:
		return nil, errors.Errorf("argument type %T not supported", typT)
	}
}

func arrayShape(s processor.Shaper) (shapes.Shape, error) {
	var sh shapes.Shape
	if devArr, ok := s.(*hostio.DeviceArray); ok {
		var err error
		sh, err = devArr.Buffer().Shape()
		if err != nil {
			return shapes.Invalid(), err
		}
	} else {
		sh = s.Shape()
	}
	if !sh.Ok() {
		return shapes.Invalid(), errors.Errorf("cannot get shape from %T: invalid shape", s)
	}
	return sh, nil
}

func shapeFromElement(el ir.Element) (shapes.Shape, error) {
	switch elT := el.(type) {
	case processor.Shaper:
		return arrayShape(elT)
	case engine.EvalShaper:
		return elT.EvalShape()
	default:
		return shapes.Invalid(), errors.Errorf("cannot get shape from %T", el)
	}
}

type namedTypeArgument struct {
	parent parentArgument
	typ    *ir.NamedType
}

func (vis *inputVisitor) newNamedTypeArgument(parent parentArgument, typ *ir.NamedType, el ir.Element) (*elements.NamedType, error) {
	named, ok := el.(engine.NamedType)
	elTyp, typeOK := el.Type().(*ir.NamedType)
	if !ok || !typeOK {
		return nil, hostio.InputTypeError(parent.Name(), typ, el)
	}
	arg := &namedTypeArgument{
		parent: parent,
		typ:    elTyp,
	}
	under, err := named.Under()
	if err != nil {
		return nil, err
	}
	underType := typ.Underlying.Val()
	if elTyp.FullName() != typ.FullName() {
		if typ.Kind() != irkind.Interface {
			return nil, hostio.InputTypeError(parent.Name(), typ, el)
		}
		underType = elTyp.Underlying.Val()
	}
	recv, err := vis.newArg(arg, underType, under)
	if err != nil {
		return nil, err
	}
	return elements.NewNamedType(arg.typ, recv), nil
}

func (arg *namedTypeArgument) Name() string {
	return arg.parent.Name() + "." + arg.typ.Name()
}

func (arg *namedTypeArgument) Type() ir.Type {
	return arg.typ
}

func (arg *namedTypeArgument) LastValue(ctx *togo.FuncInputs) (any, error) {
	return arg.parent.LastValue(ctx)
}

func (arg *namedTypeArgument) Ops() *Ops {
	return arg.parent.Ops()
}

type (
	structArgument struct {
		parentArgument
		typ   *ir.StructType
		proxy engine.Selector
	}

	fieldSelectorArgument struct {
		parent    *structArgument
		fieldName string
		field     *ir.Field
	}
)

var _ parentArgument = (*fieldSelectorArgument)(nil)

func (vis *inputVisitor) newStructArgument(parent parentArgument, typ *ir.StructType, proxy ir.Element) (*elements.Struct, error) {
	sel, err := cast.To[engine.Selector](proxy)
	if err != nil {
		return nil, hostio.InputTypeError(parent.Name(), typ, proxy)
	}
	structArg := &structArgument{
		parentArgument: parent,
		typ:            typ,
		proxy:          sel,
	}
	fields := make(map[string]ir.Element, typ.NumFields())
	for _, field := range typ.Fields.Fields() {
		name := field.Name.Name
		selector := &fieldSelectorArgument{
			parent:    structArg,
			fieldName: name,
			field:     field,
		}
		fieldExpr := &ir.SelectorExpr{
			Src: &ast.SelectorExpr{
				Sel: &ast.Ident{Name: name},
			},
			Stor: &ir.FieldStorage{Field: field},
		}
		fieldProxy, err := sel.Select(nil, fieldExpr)
		if err != nil {
			return nil, err
		}
		if fieldProxy == nil {
			return nil, errors.Errorf("field %s has no value", name)
		}
		field, err := vis.newArg(selector, field.Type(), fieldProxy)
		if err != nil {
			return nil, err
		}
		fields[name] = field
	}
	return elements.NewStruct(typ, fields)
}

func (sel *fieldSelectorArgument) Name() string {
	return sel.parent.Name() + "." + sel.fieldName
}

func (sel *fieldSelectorArgument) LastValue(ctx *togo.FuncInputs) (any, error) {
	structValue, err := togo.RtValueT[engine.Selector](ctx, sel.parent)
	if err != nil {
		return nil, err
	}
	fieldVal, err := structValue.Select(nil, &ir.SelectorExpr{
		Src:  &ast.SelectorExpr{Sel: &ast.Ident{Name: sel.fieldName}},
		Stor: sel.field.Storage(),
	})
	if err != nil {
		return nil, err
	}
	if fieldVal == nil {
		return nil, errors.Errorf("no field %s in structure instance passed as argument %s (type %s)", sel.fieldName, sel.parent.Name(), sel.parent.typ.ReferString(nil))
	}
	return fieldVal, nil
}

func (sel *fieldSelectorArgument) Ops() *Ops {
	return sel.parent.Ops()
}

func (sel *fieldSelectorArgument) Type() ir.Type {
	return sel.field.Type()
}

type (
	sliceArgument struct {
		parentArgument
		typ   *ir.SliceType
		proxy ir.FixedSlice
	}

	indexSelectorArgument struct {
		parent *sliceArgument
		index  int
		proxy  ir.Element
	}
)

func (vis *inputVisitor) newSliceArgument(parent parentArgument, typ *ir.SliceType, proxy ir.Element) (*elements.Slice, error) {
	fixed, ok := proxy.(ir.FixedSlice)
	if !ok {
		return nil, errors.Errorf("%T does not support %s", proxy, reflect.TypeFor[ir.FixedSlice]().Name())
	}
	sliceArg := &sliceArgument{
		parentArgument: parent,
		typ:            typ,
		proxy:          fixed,
	}
	elType, ok := typ.ElementType()
	if !ok {
		return nil, errors.Errorf("atomic type %s cannot be indexed", typ.ReferString(nil))
	}
	args := make([]ir.Element, fixed.Len())
	for i, iProxy := range fixed.Elements() {
		idxSel := &indexSelectorArgument{
			parent: sliceArg,
			index:  i,
			proxy:  iProxy,
		}
		var err error
		args[i], err = vis.newArg(idxSel, elType, iProxy)
		if err != nil {
			return nil, err
		}

	}
	return elements.NewSlice(typ, args)
}

func (sel *indexSelectorArgument) Type() ir.Type {
	tp, _ := sel.parent.typ.ElementType()
	return tp
}

func (sel *indexSelectorArgument) Name() string {
	return sel.parent.Name() + "." + fmt.Sprintf("[%d]", sel.index)
}

func (sel *indexSelectorArgument) LastValue(ctx *togo.FuncInputs) (any, error) {
	sliceValue, err := togo.RtValueT[*elements.Slice](ctx, sel.parent)
	if err != nil {
		return nil, err
	}
	vals := sliceValue.Elements()
	if sel.index >= len(vals) || vals[sel.index] == nil {
		return nil, errors.Errorf("no element at %d in slice instance passed as argument %s (type %s)", sel.index, sel.parent.Name(), sel.parent.typ.ReferString(nil))
	}
	return vals[sel.index], nil
}

func (sel *indexSelectorArgument) Ops() *Ops {
	return sel.parent.Ops()
}

var _ parentArgument = (*indexSelectorArgument)(nil)

type arrayArgument struct {
	parentArgument
	typ ir.ArrayType

	file  *ir.File
	shape shapes.Shape
	index int
	node  *BackendNode
}

var (
	_ processor.Argument              = (*arrayArgument)(nil)
	_ engine.NumericalElement         = (*arrayArgument)(nil)
	_ materialise.ElementMaterialiser = (*arrayArgument)(nil)
	_ flatten.Unflattener             = (*arrayArgument)(nil)
	_ engine.Slicer                   = (*arrayArgument)(nil)
	_ ir.WithLength                   = (*arrayArgument)(nil)
	_ engine.WithAxes                 = (*arrayArgument)(nil)
	_ engine.EvalShaper               = (*arrayArgument)(nil)
	_ graphNode                       = (*arrayArgument)(nil)
	_ togo.RuntimeValue               = (*arrayArgument)(nil)
)

// NewArrayArgument creates a new argument element that the graph can also use as an argument.
func (ao *Ops) NewArrayArgument(file *ir.File, parent parentArgument, typ ir.ArrayType, sh shapes.Shape) (engine.NumericalElement, error) {
	vis := &inputVisitor{file: file, ao: ao}
	return vis.newArrayArgument(parent, typ, sh)
}

func (n *arrayArgument) out() compute.Value {
	return n.node.out()
}

// NewArrayArgument creates a new argument element that the graph can also use as an argument.
func (vis *inputVisitor) newArrayArgument(parent parentArgument, typ ir.ArrayType, sh shapes.Shape) (engine.NumericalElement, error) {
	n := &arrayArgument{
		parentArgument: parent,
		typ:            typ,
		shape:          sh,
		file:           vis.file,
	}
	n.index = vis.ao.process.RegisterArg(n)
	op, err := vis.ao.Graph().Parameter(n.Name(), n.shape, nil)
	if err != nil {
		return nil, err
	}
	n.node, err = NewBackendNode(vis.ao, n.typ, op)
	if err != nil {
		return nil, err
	}
	return n, nil
}

func (n *arrayArgument) Name() string {
	return fmt.Sprintf("%s.%d", n.parentArgument.Name(), n.index)
}

// UnaryOp applies a unary operator on x.
func (n *arrayArgument) UnaryOp(env *engine.Env, expr *ir.UnaryExpr, typ ir.Type) (engine.NumericalElement, error) {
	return n.node.UnaryOp(env, expr, typ)
}

// BinaryOp applies a binary operator to x and y.
// Note that the receiver can be either the left or right argument.
func (n *arrayArgument) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return n.node.BinaryOp(env, expr, y, typ)
}

// Cast an element into a given data type.
func (n *arrayArgument) Cast(env *engine.Env, expr ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	return n.node.Cast(env, expr, target)
}

// Reshape an element.
func (n *arrayArgument) Reshape(env *engine.Env, expr ir.Expr, axisLengths []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return n.node.Reshape(env, expr, axisLengths, typ)
}

// Materialise returns the element with all its values from the graph.
func (n *arrayArgument) Materialise(mat materialise.Materialiser) (materialise.Node, error) {
	return n.node, nil
}

// Shape returns the shape of the element.
func (n *arrayArgument) Shape() shapes.Shape {
	return n.shape
}

// Shape returns the shape of the element.
func (n *arrayArgument) EvalShape() (shapes.Shape, error) {
	return n.shape, nil
}

func (n *arrayArgument) Axes(ev ir.Evaluator) (ir.FixedSlice, error) {
	return n.node.Axes(ev)
}

func (n *arrayArgument) Length(ev ir.Evaluator) (int, error) {
	return shapeLength(n.Shape())
}

func (n *arrayArgument) ToDeviceHandle(plat compute.Backend, dev compute.DeviceNum, in *togo.FuncInputs) (compute.Buffer, error) {
	array, err := togo.RtValueT[hostio.Array](in, n)
	if err != nil {
		return nil, err
	}
	sh, err := arrayShape(array)
	if err != nil {
		return nil, err
	}
	if !sh.Equal(n.shape) {
		// The type of the parameter may depend on generic parameters:
		// report the type with the shape for which the function has been compiled instead.
		want := ir.NewArrayType(&ast.ArrayType{}, n.typ.DataType(), ir.NewRank(n.shape.Dimensions))
		return nil, hostio.InputTypeError(n.parentArgument.Name(), want, array)
	}
	return toDevice(plat, dev, array)
}

func toDevice(plat compute.Backend, dev compute.DeviceNum, arr hostio.Array) (compute.Buffer, error) {
	deviceArray, err := arr.ToDevice(plat, dev)
	if err != nil {
		return nil, err
	}
	return deviceArray.Buffer(), nil
}

// NumericalConstant returns the value of a constant represented by a node.
func (n *arrayArgument) LastValue(in *togo.FuncInputs) (any, error) {
	return n.parentArgument.LastValue(in)
}

func (n *arrayArgument) Copy() engine.Copier {
	return n
}

func (n *arrayArgument) Type() ir.Type {
	return n.typ
}

// Unflatten consumes the next handles to return a GX value.
func (n *arrayArgument) Unflatten(handles *flatten.Parser) (ir.Element, error) {
	return hostio.NewDeviceArray(n.typ, handles.Next())
}

// SliceAt of the value on the first axis given an index.
func (n *arrayArgument) SliceAt(env *engine.Env, expr *ir.IndexExpr, index engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return n.node.SliceAt(env, expr, index, typ)
}

// Slice the argument.
func (n *arrayArgument) Slice(env *engine.Env, expr *ir.SliceExpr, low, high engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return nil, errors.Errorf("not implemented for %T", n)
}

// SliceArray of the value on the first axis given an index.
func (n *arrayArgument) SliceArray(env *engine.Env, expr ir.Expr, index engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return n.node.SliceArray(env, expr, index, typ)
}
