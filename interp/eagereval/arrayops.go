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

// Package eagereval implements the eager evaluation of GX functions.
package eagereval

import (
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/trace"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/csteager"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/internal/tracer/processor"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/interp/materialise"
)

type (
	// NumericalNode is a numerical element holding a reference to a backend value.
	NumericalNode interface {
		elements.Node
		materialise.Node
		hostio.Value
	}

	// EagerBackend is an interface implemented by backend only supporting eager mode.
	EagerBackend interface {
		ToElement(compute.Value, ir.Type) (NumericalNode, error)
	}
)

// Ops executes operations eagerly with a backend function.
type Ops struct {
	bck    EagerBackend
	graph  compute.Function
	fType  *ir.FuncType
	tracer trace.Callback
}

var (
	_ engine.Engine            = (*Ops)(nil)
	_ materialise.Materialiser = (*Ops)(nil)
	_ hostio.InputConverter    = (*Ops)(nil)
)

func newRegistry(bck EagerBackend, importer ir.Importer, fn compute.Function, fType *ir.FuncType, tracer trace.Callback) (*engine.Registry, *Ops) {
	ao := &Ops{bck: bck, graph: fn, fType: fType, tracer: tracer}
	proc := processor.New()
	return &engine.Registry{
		Importer:       importer,
		CompEvalEngine: ao,
		HostEngine:     ao,
		Processor:      proc,
		Runners:        interp.Runners(),
		Trace:          ao.trace,
	}, ao
}

func (ao *Ops) trace(ctx ir.Evaluator, call *ir.FuncCallExpr, args []ir.Element) error {
	if ao.tracer == nil {
		return nil
	}
	vals, err := ao.Values(args)
	if err != nil {
		return err
	}
	return ao.tracer.Trace(ctx.File(), call, vals)
}

// Graph returns the backend function executing the operations.
func (ao *Ops) Graph() compute.Function {
	return ao.graph
}

// SubGraph returns an error: sub-graphs are not supported when operations are executed eagerly.
func (ao *Ops) SubGraph(name string) (engine.Engine, error) {
	return nil, errors.Errorf("cannot create sub-graph %s: not supported in eager mode", name)
}

func (ao *Ops) toElement(ev ir.Evaluator, val compute.Value, tp ir.Type) (NumericalNode, error) {
	tp, err := concrete.Concrete(ev, tp)
	if err != nil {
		return nil, err
	}
	return ao.bck.ToElement(val, tp)
}

// Einsum calls an einstein sum on x and y given the expression in ref.
func (ao *Ops) Einsum(ev ir.Evaluator, ref *ir.EinsumExpr, x, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	xNode, err := materialise.Element(ao, x)
	if err != nil {
		return nil, err
	}
	yNode, err := materialise.Element(ao, y)
	if err != nil {
		return nil, err
	}
	dotNode, err := ao.graph.DotGeneral(xNode, ref.ReduceAxes[0], ref.BatchAxes[0], yNode, ref.ReduceAxes[1], ref.BatchAxes[1], compute.DotGeneralConfig{})
	if err != nil {
		return nil, err
	}
	return ao.toElement(ev, dotNode, typ)
}

func elementsToInt(els []engine.NumericalElement) ([]int, error) {
	axes := make([]int, len(els))
	for i, el := range els {
		var err error
		axes[i], err = elements.IntFromElement(el)
		if err != nil {
			return nil, err
		}
	}
	return axes, nil
}

// BroadcastInDim the data of an array across dimensions.
func (ao *Ops) BroadcastInDim(ctx ir.Evaluator, expr ir.Expr, x engine.NumericalElement, axisLengths []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	axes, err := elementsToInt(axisLengths)
	if err != nil {
		return nil, err
	}
	xNode, xShape, err := materialise.ElementWithShape(ao, x)
	if err != nil {
		return nil, err
	}
	broadcastAxes := make([]int, 0)
	for i, xAxis := range xShape.Dimensions {
		if xAxis > 1 {
			continue
		}
		broadcastAxes = append(broadcastAxes, i)
	}
	targetShape := shapes.Shape{
		DType:      xShape.DType,
		Dimensions: axes,
	}
	reshaped, err := ao.graph.BroadcastInDim(xNode, targetShape, broadcastAxes)
	if err != nil {
		return nil, err
	}
	return ao.toElement(ctx, reshaped, typ)
}

// Concat concatenates elements into a 1D array.
func (ao *Ops) Concat(ctx ir.Evaluator, expr ir.Expr, xs []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	nodes := make([]compute.Value, len(xs))
	for i, x := range xs {
		iNode, iShape, err := materialise.ElementWithShape(ao, x)
		if err != nil {
			return nil, err
		}
		size := iShape.DynamicSize()
		// Reshape elements to 1D arrays to work with Concat.
		iNodeArray, err := ao.graph.Reshape(iNode, size)
		if err != nil {
			return nil, err
		}
		nodes[i] = iNodeArray
	}
	array1d, err := ao.graph.Concatenate(0, nodes...)
	if err != nil {
		return nil, err
	}
	return ao.toElement(ctx, array1d, typ)
}

// Set a slice in an array.
func (ao *Ops) Set(ctx ir.Evaluator, expr *ir.FuncCallExpr, x, updates ir.Element, position []ir.Element, typ ir.Type) (ir.Element, error) {
	xNode, xShape, err := materialise.ElementWithShape(ao, x)
	if err != nil {
		return nil, err
	}
	upNode, _, err := materialise.ElementWithShape(ao, updates)
	if err != nil {
		return nil, err
	}
	positionNodes, posShape, err := materialise.AllWithShapes(ao, position)
	if err != nil {
		return nil, err
	}
	rank := len(xShape.Dimensions)
	startIndices := make([]compute.Value, rank)
	copy(startIndices, positionNodes)
	if len(positionNodes) < rank {
		zeroShape := shapes.Make(posShape[0].DType)
		zeroNode, err := constantFromBytes(ao.graph, make([]byte, zeroShape.ByteSize()), zeroShape)
		if err != nil {
			return nil, err
		}
		for i := len(positionNodes); i < rank; i++ {
			startIndices[i] = zeroNode
		}
	}
	updateShape := make([]int, rank)
	for i := range rank {
		if i < len(position) {
			updateShape[i] = 1
		} else {
			updateShape[i] = xShape.Dimensions[i]
		}
	}
	upNodeReshaped, err := ao.graph.Reshape(upNode, updateShape...)
	if err != nil {
		return nil, err
	}
	setNode, err := ao.graph.DynamicUpdateSlice(xNode, upNodeReshaped, startIndices)
	if err != nil {
		return nil, err
	}
	return ao.toElement(ctx, setNode, typ)
}

func constantFromBytes(g compute.Function, data []byte, sh shapes.Shape) (compute.Value, error) {
	if !sh.DType.IsSupported() || sh.DType.IsPacked() {
		return nil, errors.Errorf("cannot create constant: data type %v not supported", sh.DType)
	}
	if int64(len(data)) != sh.ByteSize() {
		return nil, errors.Errorf("buffer size is %d but shape specifies a buffer size of %d", len(data), sh.ByteSize())
	}
	flat := dtypes.UnsafeAnySliceFromBytes(unsafe.Pointer(unsafe.SliceData(data)), sh.DType, sh.Size())
	return g.Constant(flat, sh.Dimensions...)
}

func (ao *Ops) nodeFromArray(val *hostio.HostArray, typ ir.Type) (NumericalNode, error) {
	cstNode, err := ao.graph.Constant(val.FlatData(), val.Shape().Dimensions...)
	if err != nil {
		return nil, err
	}
	return ao.bck.ToElement(cstNode, typ)
}

// NodeFromArray returns a node from an array GX value.
func (ao *Ops) NodeFromArray(val *hostio.HostArray) (materialise.Node, error) {
	return ao.nodeFromArray(val, val.Type())
}

// ElementsFromNodes returns a slice of elements from nodes
func (ao *Ops) ElementsFromNodes(ev ir.Evaluator, nodes []compute.Value, types []ir.Type) ([]ir.Element, error) {
	els := make([]ir.Element, len(nodes))
	for i, node := range nodes {
		var err error
		els[i], err = ao.toElement(ev, node, types[i])
		if err != nil {
			return nil, err
		}
	}
	return els, nil
}

type constant struct {
	*elements.ConstantNode[NumericalNode]
}

var (
	_ cmp.Canonical                   = (*constant)(nil)
	_ engine.ConstantElement          = (*constant)(nil)
	_ engine.Element                  = (*constant)(nil)
	_ elements.ArraySlicer            = (*constant)(nil)
	_ engine.Slicer                   = (*constant)(nil)
	_ engine.Copier                   = (*constant)(nil)
	_ engine.WithAxes                 = (*constant)(nil)
	_ ir.WithLength                   = (*constant)(nil)
	_ engine.EvalShaper               = (*constant)(nil)
	_ togo.CompileValue               = (*constant)(nil)
	_ materialise.Node                = (*constant)(nil)
	_ materialise.ElementMaterialiser = (*constant)(nil)
	_ hostio.Value                    = (*constant)(nil)
)

func (c *constant) Copy() engine.Copier {
	return c
}

// GoValue of the underlying element.
func (c *constant) GoValue() (any, error) {
	return c.Node(), nil
}

// Materialise returns the element with all its values from the graph.
func (c *constant) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return c, nil
}

// ElementFromHostValue returns transforms an atomic literal element into an element specific to the ArrayOps implementation.
func (ao *Ops) ElementFromHostValue(ev ir.Evaluator, cst engine.Constant) (engine.ConstantElement, error) {
	base, err := elements.NewConstantNode(ev, ao, cst, ao.bck.ToElement)
	if err != nil {
		return nil, err
	}
	return &constant{ConstantNode: base}, nil
}

// DefineGlobalConst defines a global constant for the interpreter.
func (ao *Ops) DefineGlobalConst(_ ir.Storage, el ir.Element) (ir.Element, error) {
	return el, nil
}

// EvalCond evaluates a condition, typically for an if statement.
func (ao *Ops) EvalCond(ev ir.Evaluator, el ir.Element) (bool, error) {
	return constants.Convert(constants.CBool, el)
}

type inputFactory struct {
	visit func(suffix string, want ir.Type, el ir.Element) error
}

var _ elements.Factory[ir.Element] = inputFactory{}

func checkInputElement(tev ir.TypeEval, name string, want ir.Type, el ir.Element) error {
	if el == nil || el.Type() == nil {
		return hostio.InputTypeError(name, want, el)
	}
	if tp, ok := want.(*ir.GenericTypeParam); ok {
		var err error
		if want, err = concrete.Concrete(tev, tp); err != nil {
			return err
		}
	}
	if ir.IsUnknown(el.Type()) {
		switch ir.Underlying(want).(type) {
		case *ir.StructType, *ir.SliceType:
			return hostio.InputTypeError(name, want, el)
		}
		return nil
	}
	ok, err := ir.AssignableTo(tev, el.Type(), want)
	if err != nil {
		return err
	}
	if !ok {
		return hostio.InputTypeError(name, want, el)
	}
	return nil
}

func isDynamicElement(el ir.Element) bool {
	if slice, ok := el.(*elements.Slice); ok {
		return slices.ContainsFunc(slice.Elements(), isDynamicElement)
	}
	length, err := elements.IntFromElement(el)
	return err == nil && length == shapes.DynamicDim
}

func hasDynamicAxis(ev ir.Evaluator, typ ir.Type) (bool, error) {
	arr := ir.ToArrayType(typ)
	if arr == nil || arr.Rank().IsAtomic() {
		return false, nil
	}
	for _, axis := range arr.Rank().Axes() {
		x := axis.AsExpr()
		if x == nil {
			continue
		}
		if dim, ok := ir.IntLiteral(x); ok {
			if dim == shapes.DynamicDim {
				return true, nil
			}
			continue
		}
		if castExpr, ok := x.(*ir.NumberCastExpr); ok {
			x = castExpr.X
		}
		if unpack, ok := x.(*ir.UnpackExpr); ok {
			x = unpack.X
		}
		el, err := ev.EvalExpr(x)
		if err != nil {
			return false, err
		}
		if isDynamicElement(el) {
			return true, nil
		}
	}
	return false, nil
}

func (ao *Ops) checkOpShape(ev ir.Evaluator, typ ir.Type, el ir.Element) error {
	node, ok := el.(NumericalNode)
	if !ok {
		return nil
	}
	if !ir.IsUnknown(node.Type()) {
		dynamic, err := hasDynamicAxis(ev, node.Type())
		if err != nil || !dynamic {
			return err
		}
	}
	dynamic, err := hasDynamicAxis(ev, typ)
	if err != nil || !dynamic {
		return err
	}
	_, err = ao.graph.Builder().OpShape(node.Value())
	return err
}

func (f inputFactory) NewNamedType(typ ir.TypeMethods, under ir.Element) (ir.Element, error) {
	valNamed, err := cast.To[*ir.NamedType](typ)
	if err != nil {
		return nil, err
	}
	if err := f.visit("", valNamed.Underlying.Val(), under); err != nil {
		return nil, err
	}
	return elements.NewNamedType(typ, under), nil
}

func (f inputFactory) NewStruct(typ *ir.StructType, fields map[string]ir.Element) (ir.Element, error) {
	for _, field := range typ.Fields.Fields() {
		if !ir.ValidIdent(field.Name) {
			continue
		}
		fieldName := field.Name.Name
		if err := f.visit("."+fieldName, field.Type(), fields[fieldName]); err != nil {
			return nil, err
		}
	}
	return elements.NewStruct(typ, fields)
}

func (f inputFactory) NewSlice(typ ir.Type, values []ir.Element) (ir.Element, error) {
	sliceType, err := cast.To[*ir.SliceType](ir.Underlying(typ))
	if err != nil {
		return nil, err
	}
	elementType, ok := sliceType.ElementType()
	if !ok {
		return nil, fmterr.Internalf("cannot get element type of %s", typ.ReferString(nil))
	}
	for i, item := range values {
		if err := f.visit(fmt.Sprintf("[%d]", i), elementType, item); err != nil {
			return nil, err
		}
	}
	return elements.NewSlice(typ, values)
}

func (ao *Ops) elementFromValue(ev ir.Evaluator, field *ir.Field, val hostio.Value) (ir.Element, error) {
	if ao.fType != nil && slices.Contains(ao.fType.GenParams.Fields.Fields(), field) {
		return interp.HostValueToElement(ao, ev, field, val)
	}
	tev, err := cast.To[ir.TypeEval](ev)
	if err != nil {
		return nil, err
	}
	name := ""
	if field.Name != nil {
		name = field.Name.Name
	}
	if err := elements.Walk(func(path string, want ir.Type, el ir.Element) error {
		return checkInputElement(tev, strings.TrimPrefix(name+path, "."), want, el)
	}, field.Type(), val); err != nil {
		return nil, err
	}
	opShapeFactory := inputFactory{
		visit: func(_ string, want ir.Type, el ir.Element) error {
			return ao.checkOpShape(ev, want, el)
		},
	}
	el, err := elements.TransformWith(opShapeFactory, func(leaf ir.Element) (ir.Element, error) {
		leafVal, err := cast.To[hostio.Value](leaf)
		if err != nil {
			return nil, err
		}
		if arr, ok := leafVal.(*hostio.HostArray); ok {
			return ao.nodeFromArray(arr, arr.Type())
		}
		return ao.toElement(ev, leafVal, leafVal.Type())
	}, val)
	if err != nil {
		return nil, err
	}
	if err := ao.checkOpShape(ev, field.Type(), el); err != nil {
		return nil, err
	}
	return el, nil
}

// ElementFromReceiverValue converts a function receiver value into an element.
func (ao *Ops) ElementFromReceiverValue(ev ir.Evaluator, field *ir.Field, val hostio.Value) (ir.Element, error) {
	return ao.elementFromValue(ev, field, val)
}

// ElementFromArgValue converts a function argument value into an element.
func (ao *Ops) ElementFromArgValue(ev ir.Evaluator, field *ir.Field, _ int, val hostio.Value) (ir.Element, error) {
	return ao.elementFromValue(ev, field, val)
}

// Values returns the GX values computed by the backend for elements.
func (ao *Ops) Values(els []ir.Element) ([]hostio.Value, error) {
	vals := make([]hostio.Value, len(els))
	for i, el := range els {
		var err error
		vals[i], err = elements.Transform(func(leaf ir.Element) (hostio.Value, error) {
			if _, ok := leaf.(engine.ConstantElement); ok {
				return togo.CpValueT[hostio.Value](leaf)
			}
			if _, ok := leaf.(NumericalNode); !ok {
				if unf, ok := leaf.(flatten.Unflattener); ok {
					unflattened, err := unf.Unflatten(nil)
					if err != nil {
						return nil, err
					}
					return cast.To[hostio.Value](unflattened)
				}
			}
			return cast.To[hostio.Value](leaf)
		}, el)
		if err != nil {
			return nil, err
		}
	}
	return vals, nil
}

func (ao *Ops) alignLeafType(env *engine.Env, ev ir.Evaluator, tpcmp ir.TypeEval, leaf, tmplLeaf ir.Element) (ir.Element, error) {
	if leaf == nil {
		return nil, errors.New("cannot rebuild nil leaf element")
	}
	wantType := tmplLeaf.Type()
	if wantType == nil || ir.IsUnknown(wantType) {
		return leaf, nil
	}
	if leafType := leaf.Type(); leafType != nil {
		eq, err := ir.Equal(tpcmp, leafType, wantType)
		if err != nil {
			return nil, err
		}
		if eq {
			return leaf, nil
		}
	}
	if cst, ok := leaf.(engine.ConstantElement); ok {
		casted, err := csteager.Cast(env, nil, wantType, cst.Constant())
		if err != nil {
			return nil, err
		}
		if casted != nil {
			return ao.ElementFromHostValue(ev, casted)
		}
	}
	node, ok := leaf.(materialise.Node)
	if !ok {
		return leaf, nil
	}
	return ao.toElement(ev, node.Value(), wantType)
}

// RebuildFromTemplate reconstructs an element with the composite wrapper
// structure and leaf IR types of tmpl from the flattened leaves of val.
func (ao *Ops) RebuildFromTemplate(env *engine.Env, val, tmpl ir.Element) (ir.Element, error) {
	leaves, err := flatten.Flatten(val)
	if err != nil {
		return nil, err
	}
	ev := env.ExprEval()
	tpcmp, err := cast.To[ir.TypeEval](ev)
	if err != nil {
		return nil, err
	}
	next := 0
	out, err := elements.Transform(func(tmplLeaf ir.Element) (ir.Element, error) {
		if tmplLeaf == nil {
			return nil, errors.New("cannot rebuild nil template element")
		}
		if next >= len(leaves) {
			return nil, errors.Errorf("not enough elements to rebuild %T", tmplLeaf)
		}
		leaf := leaves[next]
		next++
		return ao.alignLeafType(env, ev, tpcmp, leaf, tmplLeaf)
	}, tmpl)
	if err != nil {
		return nil, err
	}
	if next != len(leaves) {
		return nil, errors.Errorf("%d unexpected trailing elements", len(leaves)-next)
	}
	return out, nil
}
