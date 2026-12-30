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

package elements

import (
	"strings"

	"github.com/pkg/errors"
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/algexpr"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	// ArraySlicer is a state element with an array that can be sliced.
	ArraySlicer interface {
		engine.NumericalElement
		SliceArray(env *engine.Env, expr ir.Expr, index engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error)
		Type() ir.Type
	}

	// Unpacker unpacks the elements it contains into a tuple.
	Unpacker interface {
		Unpack(ev ir.Evaluator) (ir.Element, error)
	}

	// ISlice is an interface implemented by all slice elements.
	ISlice interface {
		ir.Element
		ir.WithExpr
		ir.WithLength
		cmp.Canonical
		engine.Slicer
		engine.Slice
		Unpacker
	}
)

// Slice element storing a slice of elements.
type Slice struct {
	typ    ir.Type
	values []ir.Element
}

var (
	_ ISlice                 = (*Slice)(nil)
	_ ir.FixedSlice          = (*Slice)(nil)
	_ coreiface.WithElements = (*Slice)(nil)
	_ engine.Copier          = (*Slice)(nil)
	_ coreiface.IndexSetter  = (*Slice)(nil)
	_ walkable               = (*Slice)(nil)
)

// NewSlice returns a slice from a slice of elements.
func NewSlice(typ ir.Type, elements []ir.Element) (*Slice, error) {
	var err error
	if typ.Kind() != irkind.Slice {
		err = fmterr.Internal(errors.Errorf("cannot create a slice of type %s", typ.ReferString(nil)))
	}
	n := &Slice{typ: typ}
	if err != nil {
		return n, err
	}
	for _, el := range elements {
		n.AppendInPlace(el)
	}
	return n, nil
}

// Flatten returns the elements of the slice.
func (n *Slice) Flatten() ([]ir.Element, error) {
	return flatten.Flatten(n.values...)
}

// SliceElement unwraps el to its underlying element, asserts engine.Slicer, and slices it.
func SliceElement(env *engine.Env, expr *ir.SliceExpr, el ir.Element, axes []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	underElement, err := coreiface.Underlying(el)
	if err != nil {
		return nil, err
	}
	slicer, isSlicer := underElement.(engine.Slicer)
	if !isSlicer {
		return nil, sliceUnsupportedError(env, expr, el)
	}
	return slicer.Slice(env, expr, axes, typ)
}

func sliceUnsupportedError(env *engine.Env, expr *ir.SliceExpr, el ir.Element) error {
	exprSource := "<nil>"
	if expr != nil && expr.X != nil {
		exprSource = expr.X.SourceString(nil)
	}
	if env != nil && env.Context() != nil && expr != nil && expr.Src != nil && expr.Src.X != nil {
		return fmterr.InternalAt(env.File().FileSet(), expr.Src, "slice expression not supported for %s expression (element: %T)", exprSource, el)
	}
	return fmterr.Internalf("slice expression not supported for %s expression (element: %T)", exprSource, el)
}

// Slice returns a slice of a slice.
func (n *Slice) Slice(env *engine.Env, expr *ir.SliceExpr, axes []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	if len(axes) == 0 {
		return nil, fmterr.Internalf("slice expression has no axes")
	}
	ax := axes[0]
	lowIndex, err := n.lowBound(ax.Low)
	if err != nil {
		return nil, err
	}
	highIndex, err := n.highBound(ax.High)
	if err != nil {
		return nil, err
	}
	if lowIndex > highIndex {
		return nil, errors.Errorf("invalid slice bounds: %d > %d", lowIndex, highIndex)
	}
	stride, err := sliceStride(ax.Stride)
	if err != nil {
		return nil, err
	}
	underTyp := ir.Underlying(typ)
	if vt, ok := underTyp.(*ir.VarArgsType); ok {
		underTyp = vt.Typ
	}
	values := n.values[lowIndex:highIndex]
	if stride != 1 {
		values = stridedValues(n.values, lowIndex, highIndex, stride)
	}
	if len(axes) > 1 {
		values, err = sliceSubElements(env, expr, values, axes[1:], underTyp)
		if err != nil {
			return nil, err
		}
	}
	res, err := NewSlice(underTyp, values)
	if err != nil {
		return nil, err
	}
	return WrapNamedType(typ, res), nil
}

func sliceSubElements(env *engine.Env, expr *ir.SliceExpr, values []ir.Element, subAxes []engine.SliceAxis, underTyp ir.Type) ([]ir.Element, error) {
	sliceType, ok := underTyp.(*ir.SliceType)
	if !ok {
		return nil, fmterr.Internalf("cannot slice %T across multiple axes", underTyp)
	}
	elementType, ok := sliceType.ElementType()
	if !ok {
		return nil, fmterr.Internalf("cannot get element type of %s", sliceType.ReferString(nil))
	}
	var subExpr *ir.SliceExpr
	if expr != nil {
		exprCopy := *expr
		if len(exprCopy.Axes) > 1 {
			exprCopy.Axes = exprCopy.Axes[1:]
		} else {
			exprCopy.Axes = nil
		}
		exprCopy.Typ = elementType
		subExpr = &exprCopy
	}
	slicedValues := make([]ir.Element, len(values))
	for i, element := range values {
		var err error
		slicedValues[i], err = SliceElement(env, subExpr, element, subAxes, elementType)
		if err != nil {
			return nil, err
		}
	}
	return slicedValues, nil
}

// WrapNamedType recursively wraps el in NamedType elements matching any outer NamedType layers of typ.
func WrapNamedType(typ ir.Type, el ir.Element) ir.Element {
	nType, ok := typ.(*ir.NamedType)
	if !ok {
		return el
	}
	if nType.Underlying != nil {
		el = WrapNamedType(nType.Underlying.Val(), el)
	}
	return NewNamedType(nType, el)
}

func (n *Slice) highBound(high engine.NumericalElement) (int, error) {
	if high == nil {
		return len(n.values), nil
	}
	i, err := IntFromElement(high)
	if err != nil {
		return -1, err
	}
	if i < 0 || i > len(n.values) {
		return -1, errors.Errorf("higher slice bound out of range [:%d] with %d elements", i, len(n.values))
	}
	return i, nil
}

func (n *Slice) lowBound(low engine.NumericalElement) (int, error) {
	if low == nil {
		return 0, nil
	}
	i, err := IntFromElement(low)
	if err != nil {
		return -1, err
	}
	if i < 0 || i > len(n.values) {
		return -1, errors.Errorf("lower slice bound out of range [%d:%d]", i, len(n.values))
	}
	return i, nil
}

func sliceStride(stride engine.NumericalElement) (int, error) {
	if stride == nil {
		return 1, nil
	}
	s, err := IntFromElement(stride)
	if err != nil {
		return 0, err
	}
	if s <= 0 {
		return 0, errors.Errorf("slice stride %d must be positive", s)
	}
	return s, nil
}

func stridedValues(src []ir.Element, low, high, stride int) []ir.Element {
	if low >= high {
		return nil
	}
	values := make([]ir.Element, 0, 1+(high-low-1)/stride)
	for i := low; i < high; {
		values = append(values, src[i])
		if high-i <= stride {
			break
		}
		i += stride
	}
	return values
}

// SliceAt returns the element at a given position in the slice.
func (n *Slice) SliceAt(_ *engine.Env, expr *ir.IndexExpr, index engine.NumericalElement, _ ir.Type) (ir.Element, error) {
	return SliceVals(expr, index, n.values)
}

// Type of the slice.
func (n *Slice) Type() ir.Type {
	return n.typ
}

// Kind of the element.
func (*Slice) Kind() irkind.Kind {
	return irkind.Slice
}

// Append elements to a copy of the slice.
func (n *Slice) Append(_ *ir.FuncCallExpr, args []ir.Element) engine.Slice {
	values := append([]ir.Element{}, n.values...)
	r := &Slice{typ: n.typ, values: values}
	for _, el := range args {
		r.AppendInPlace(el)
	}
	return r
}

// AppendInPlace appends an element to the slice without creating a copy of the slice.
func (n *Slice) AppendInPlace(el ir.Element) {
	n.values = append(n.values, unpack(el)...)
}

// Expr returns the IR expression representing the slice.
func (n *Slice) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	ext := &ir.SliceLitExpr{
		Typ:  n.typ,
		Elts: make([]ir.Expr, n.Len()),
	}
	for i, el := range n.values {
		var err error
		ext.Elts[i], err = ir.ToSingleExpr(ev, src, el)
		if err != nil {
			return nil, err
		}
	}
	return []ir.Expr{ext}, nil
}

// AlgExpr returns an algebraic expression.
func (n *Slice) AlgExpr(eva ir.Evaluator) (cmp.Expr, error) {
	els := make([]cmp.Expr, len(n.values))
	for i, el := range n.values {
		var err error
		els[i], err = cmp.ToAlgExpr(eva, el)
		if err != nil {
			return nil, err
		}
	}
	return algexpr.NewSlice(n.Type(), els), nil
}

// Elements stored in the slice.
func (n *Slice) Elements() []ir.Element {
	return n.values
}

// Unpack the values of the slice into a tuple.
func (n *Slice) Unpack(ev ir.Evaluator) (ir.Element, error) {
	return TupleFromElements(n.values)
}

// Copy the slice.
func (n *Slice) Copy() engine.Copier {
	values := make([]ir.Element, len(n.values))
	for i, val := range n.values {
		values[i] = engine.Copy(val)
	}
	return &Slice{typ: n.typ, values: values}
}

// Walk the slice with a walker.
func (n *Slice) Walk(w walker) (ir.Element, error) {
	return w.Slice(n)
}

// SetAt an element at a given index.
// Returns an error if the index is out of bounds.
func (n *Slice) SetAt(index ir.Element, val ir.Element) error {
	i, err := IntFromElement(index)
	if err != nil {
		return err
	}
	if i < 0 || i >= len(n.values) {
		return errors.Errorf("invalid argument: index %d out of bounds [0:%d]", i, len(n.values))
	}
	n.values[i] = val
	return nil
}

func (n *Slice) hasScalarElementType() bool {
	sliceType, ok := ir.Underlying(n.typ).(*ir.SliceType)
	if !ok {
		return false
	}
	elt, ok := sliceType.ElementType()
	if !ok {
		return false
	}
	k := ir.Underlying(elt).Kind()
	return k != irkind.Invalid && irkind.IsConcrete(k)
}

func (n *Slice) elementLength(el ir.Element, scalarElts bool) (int, error) {
	core, err := coreiface.ToCore(el)
	if err != nil {
		return 0, err
	}
	if core.Type().Kind() == irkind.Tuple {
		tuple, err := cast.ToIfDef[*Tuple](core)
		if err != nil {
			return 0, err
		}
		return len(tuple.Elements()), nil
	}
	if !ir.IsUnknown(core.Type()) || !scalarElts {
		return 1, nil
	}
	shaper, err := cast.ToIfDef[engine.EvalShaper](core)
	if err != nil {
		return 0, err
	}
	sh, err := shaper.EvalShape()
	if err != nil {
		return 0, err
	}
	if !sh.Ok() {
		return 0, undef.Err()
	}
	if len(sh.Dimensions) == 0 {
		return 1, nil
	}
	if len(sh.Dimensions) != 1 {
		return 0, errors.Errorf("cannot determine length of %s element in %s", sh, n.typ.ReferString(nil))
	}
	if sh.Dimensions[0] < 0 {
		return 0, undef.Err()
	}
	return sh.Dimensions[0], nil
}

// Length returns the value corresponding to calling the built-in len.
func (n *Slice) Length(ev ir.Evaluator) (int, error) {
	l := 0
	scalarElts := n.hasScalarElementType()
	for _, el := range n.Elements() {
		elLen, err := n.elementLength(el, scalarElts)
		if err != nil {
			return -1, err
		}
		l += elLen
	}
	return l, nil
}

// Len returns the number of elements in the slice.
func (n *Slice) Len() int {
	return len(n.values)
}

// GoValue of the underlying element.
func (n *Slice) GoValue() (any, error) {
	return coreiface.MapSlice(togo.CpValue, n.values)
}

func (n *Slice) hasCompositeElements() bool {
	sliceType, ok := ir.Underlying(n.typ).(*ir.SliceType)
	if !ok {
		return false
	}
	elt, ok := sliceType.ElementType()
	if !ok {
		return false
	}
	switch elt.Kind() {
	case irkind.Array, irkind.Slice, irkind.Struct:
		return true
	default:
		return false
	}
}

// SourceString returns the values of the slice as a string without the type.
func (n *Slice) SourceString(from *ir.File) string {
	if len(n.values) == 0 {
		return "{}"
	}
	if n.hasCompositeElements() {
		var bld strings.Builder
		bld.WriteString("{\n")
		for _, el := range n.values {
			bld.WriteString(gxfmt.Indent(ir.SourceString(from, el)))
			bld.WriteString(",\n")
		}
		bld.WriteString("}")
		return bld.String()
	}
	ss := make([]string, len(n.values))
	for i, el := range n.values {
		ss[i] = ir.SourceString(from, el)
	}
	return "{" + strings.Join(ss, ", ") + "}"
}

// DefineString returns the GX source code of the implementation.
func (n *Slice) DefineString(from *ir.File) string {
	return n.typ.ReferString(from) + n.SourceString(from)
}

// String returns a string representation of the slice.
func (n *Slice) String() string {
	return n.DefineString(nil)
}

// SliceFromElement returns a slice if the element is one, an error otherwise.
func SliceFromElement(el ir.Element) (*Slice, error) {
	under, err := coreiface.Underlying(el)
	if err != nil {
		return nil, err
	}
	return cast.To[*Slice](under)
}

// SliceFromShape returns a slice of integer constant elements representing axlens.
func SliceFromShape(eng engine.Engine, ctx ir.Evaluator, axlens []int) (*Slice, error) {
	axes := make([]ir.Element, len(axlens))
	for i, axisSize := range axlens {
		iEl, err := numbers.NewConstant(ir.IntType(), axisSize)
		if err != nil {
			return nil, err
		}
		axes[i], err = eng.ElementFromHostValue(ctx, iEl)
		if err != nil {
			return nil, err
		}
	}
	return NewSlice(ir.IntSliceType(), axes)
}
