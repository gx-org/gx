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

package elements

import (
	"fmt"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
)

// walkable is an element that can be walked.
type walkable interface {
	ir.Element
	// Walk the element and its children.
	Walk(walker) (ir.Element, error)
}

// walker walks across a tree of elements.
type walker interface {
	// NamedType walks through a named type.
	NamedType(*NamedType) (ir.Element, error)
	// Struct walks through a structure.
	Struct(*Struct) (ir.Element, error)
	// Slice walks through a slice.
	Slice(*Slice) (ir.Element, error)
}

// ErrSkip may be returned by a Walk callback to skip walking the children of
// the current composite element while continuing with its siblings.
var ErrSkip = errors.New("skip")

// roWalker walks through an element tree in pre-order without modifying it.
type roWalker struct {
	visit func(path string, want ir.Type, el ir.Element) error
	path  string
}

func (w roWalker) process(want ir.Type, el ir.Element) error {
	if err := w.visit(w.path, want, el); err != nil {
		if errors.Is(err, ErrSkip) {
			return nil
		}
		return err
	}
	if walkable, canWalk := el.(walkable); canWalk {
		_, err := walkable.Walk(w)
		return err
	}
	return nil
}

func namedUnderlyingType(typ ir.TypeMethods) (ir.Type, error) {
	named, err := cast.To[*ir.NamedType](typ)
	if err != nil {
		return nil, err
	}
	if named.Underlying == nil {
		return nil, fmterr.Internalf("named type %s has no underlying type", named.ReferString(nil))
	}
	return named.Underlying.Val(), nil
}

func sliceElementType(typ ir.Type) (ir.Type, error) {
	slicer, err := cast.To[ir.SlicerType](ir.Underlying(typ))
	if err != nil {
		return nil, err
	}
	elemType, ok := slicer.ElementType()
	if !ok {
		return nil, fmterr.Internalf("cannot get element type of %s", typ.ReferString(nil))
	}
	return elemType, nil
}

// NamedType walks the underlying element of a named type.
func (w roWalker) NamedType(n *NamedType) (ir.Element, error) {
	underType, err := namedUnderlyingType(n.typ)
	if err != nil {
		return nil, err
	}
	under, err := n.Under()
	if err != nil {
		return nil, err
	}
	return n, w.process(underType, under)
}

// Struct walks the field values of a structure in declaration order.
func (w roWalker) Struct(s *Struct) (ir.Element, error) {
	for _, field := range s.typ.Fields.Fields() {
		if !ir.ValidIdent(field.Name) {
			continue
		}
		fieldName := field.Name.Name
		child := roWalker{visit: w.visit, path: w.path + "." + fieldName}
		if err := child.process(field.Type(), s.fields[fieldName]); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Slice walks the elements of a slice.
func (w roWalker) Slice(s *Slice) (ir.Element, error) {
	elemType, err := sliceElementType(s.typ)
	if err != nil {
		return nil, err
	}
	for i, el := range s.values {
		child := roWalker{visit: w.visit, path: fmt.Sprintf("%s[%d]", w.path, i)}
		if err := child.process(elemType, el); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Walk calls visit on every slot of el in pre-order (parents before children),
// passing the slot's path relative to the root and the type its parent declares
// for it (or want for the root). Returning ErrSkip skips the children of the
// current composite element and continues with its siblings.
func Walk(visit func(path string, want ir.Type, el ir.Element) error, want ir.Type, el ir.Element) error {
	return roWalker{visit: visit}.process(want, el)
}

// Factory creates composite elements when transforming an element tree.
type Factory[T ir.Element] interface {
	NewNamedType(typ ir.TypeMethods, under T) (T, error)
	NewStruct(typ *ir.StructType, fields map[string]T) (T, error)
	NewSlice(typ ir.Type, values []T) (T, error)
}

type defaultFactory[T ir.Element] struct{}

var _ Factory[ir.Element] = defaultFactory[ir.Element]{}

func (defaultFactory[T]) NewNamedType(typ ir.TypeMethods, under T) (T, error) {
	return cast.To[T](NewNamedType(typ, under))
}

func (defaultFactory[T]) NewStruct(typ *ir.StructType, fields map[string]T) (T, error) {
	elFields := make(map[string]ir.Element, len(fields))
	for k, v := range fields {
		elFields[k] = v
	}
	s, err := NewStruct(typ, elFields)
	if err != nil {
		var zero T
		return zero, err
	}
	return cast.To[T](s)
}

func (defaultFactory[T]) NewSlice(typ ir.Type, values []T) (T, error) {
	elValues := make([]ir.Element, len(values))
	for i, v := range values {
		elValues[i] = v
	}
	s, err := NewSlice(typ, elValues)
	if err != nil {
		var zero T
		return zero, err
	}
	return cast.To[T](s)
}

// trWalker transforms the leaves of the elements it walks through.
type trWalker[T ir.Element] struct {
	factory Factory[T]
	cb      func(want ir.Type, leaf ir.Element) (T, error)
}

func (w trWalker[T]) process(want ir.Type, el ir.Element) (T, error) {
	if walkable, canWalk := el.(walkable); canWalk {
		res, err := walkable.Walk(w)
		if err != nil {
			var zero T
			return zero, err
		}
		if res == nil {
			var zero T
			return zero, nil
		}
		return cast.To[T](res)
	}
	return w.cb(want, el)
}

// NamedType returns a new named type with the transformed underlying element.
func (w trWalker[T]) NamedType(n *NamedType) (ir.Element, error) {
	underType, err := namedUnderlyingType(n.typ)
	if err != nil {
		return nil, err
	}
	under, err := n.Under()
	if err != nil {
		return nil, err
	}
	underT, err := w.process(underType, under)
	if err != nil {
		return nil, err
	}
	return w.factory.NewNamedType(n.typ, underT)
}

// Struct returns a new structure with the transformed field values, iterating in declaration order.
func (w trWalker[T]) Struct(s *Struct) (ir.Element, error) {
	fields := make(map[string]T, len(s.fields))
	for _, field := range s.typ.Fields.Fields() {
		if !ir.ValidIdent(field.Name) {
			continue
		}
		name := field.Name.Name
		fieldVal, ok := s.fields[name]
		if !ok {
			continue
		}
		val, err := w.process(field.Type(), fieldVal)
		if err != nil {
			return nil, err
		}
		fields[name] = val
	}
	return w.factory.NewStruct(s.typ, fields)
}

// Slice returns a new slice with the transformed elements.
func (w trWalker[T]) Slice(s *Slice) (ir.Element, error) {
	elemType, err := sliceElementType(s.typ)
	if err != nil {
		return nil, err
	}
	values := make([]T, len(s.values))
	for i, el := range s.values {
		if values[i], err = w.process(elemType, el); err != nil {
			return nil, err
		}
	}
	return w.factory.NewSlice(s.typ, values)
}

// TransformTypedWith recursively transforms an element using factory to create
// NamedType, Struct, and Slice elements and cb to transform leaves.
// Each leaf callback receives the expected type want for its slot: for a leaf
// root this is the want argument passed here, while for children of composites
// want is derived from the value's own composite type rather than the root want.
// want may be an *ir.GenericTypeParam; resolving it is left to the caller.
func TransformTypedWith[T ir.Element](factory Factory[T], cb func(want ir.Type, leaf ir.Element) (T, error), want ir.Type, el ir.Element) (T, error) {
	return trWalker[T]{factory: factory, cb: cb}.process(want, el)
}

// TransformTyped recursively transforms an element into another, passing the
// expected type of each leaf slot to cb.
// See TransformTypedWith for how want is derived for roots and composite children.
func TransformTyped[T ir.Element](cb func(want ir.Type, leaf ir.Element) (T, error), want ir.Type, el ir.Element) (T, error) {
	return TransformTypedWith(defaultFactory[T]{}, cb, want, el)
}

// TransformWith recursively transforms an element using factory to create
// NamedType, Struct, and Slice elements and cb to transform leaves.
func TransformWith[T ir.Element](factory Factory[T], cb func(ir.Element) (T, error), el ir.Element) (T, error) {
	return TransformTypedWith(factory, func(_ ir.Type, leaf ir.Element) (T, error) {
		return cb(leaf)
	}, nil, el)
}

// Transform recursively transforms an element into another.
func Transform[T ir.Element](cb func(ir.Element) (T, error), el ir.Element) (T, error) {
	return TransformWith(defaultFactory[T]{}, cb, el)
}
