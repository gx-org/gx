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

package ir

import (
	"fmt"
	"go/token"
	"slices"

	"github.com/gx-org/gx/build/ir/annotations"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
)

// IMethod is a method defined in an interface.
type IMethod struct {
	// Anns are annotations attached to the method.
	Anns annotations.Annotations
	// IFace is the interface owning the method.
	IFace *Interface

	// Src is the source defining the method.
	Src *ast.Field
	// FType is the function signature of the method.
	FType *FuncType
}

var _ PkgFunc = (*IMethod)(nil)

func (*IMethod) node()         {}
func (*IMethod) storage()      {}
func (*IMethod) storageValue() {}
func (*IMethod) pkgFunc()      {}

// Node returns the node in the AST tree.
func (m *IMethod) Node() ast.Node { return m.Src }

// New returns a new function given a source, a file, and a type.
func (m *IMethod) New() PkgFunc {
	n := *m
	return &n
}

// Same returns true if the other storage is this storage.
func (m *IMethod) Same(o Storage) bool {
	return Storage(m) == o
}

// SourceSignature returns a string representing the method.
func (m *IMethod) SourceSignature(from *File) string {
	return m.FType.SourceSignature(from, m.NameDef())
}

// Annotations returns the annotations attached to the function.
func (m *IMethod) Annotations() *annotations.Annotations {
	return &m.Anns
}

// Doc returns associated documentation or nil.
func (m *IMethod) Doc() *ast.CommentGroup {
	return m.Src.Doc
}

// FuncType returns the concrete type of the function.
func (m *IMethod) FuncType() *FuncType {
	return m.FType
}

// Type returns the type of the function.
func (m *IMethod) Type() Type {
	return m.FType
}

// Name of the function.
func (m *IMethod) Name() string {
	return m.NameDef().Name
}

// NameDef returns the name identifier of the method.
func (m *IMethod) NameDef() *ast.Ident {
	return m.Src.Names[0]
}

// File owning the function.
func (m *IMethod) File() *File {
	return m.IFace.File()
}

// DefineString returns the GX source code of the node.
func (m *IMethod) DefineString(from *File) string {
	return m.FType.SourceSignature(from, m.NameDef())
}

// ReferString returns the string representation of the node in an error message.
func (m *IMethod) ReferString(from *File) string {
	name := m.Name()
	if name != "" {
		return name
	}
	return m.FuncType().ReferString(from)
}

// Unroll the type.
func (m *IMethod) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(m.NameDef(), "%T does not support unrolling", m)
}

// Value returns a reference to the function.
func (m *IMethod) Value(x Expr) Expr {
	return NewFuncValExpr(x, m)
}

// Visit traverses the interface method declaration and its signature.
func (m *IMethod) Visit(f Finder) {
	if !considerPtr(f, m, m.Src) {
		return
	}
	m.FType.visitSignatureFields(f)
}

// Interface represents a set of types.
type Interface struct {
	BaseType[*ast.InterfaceType]
	FFile *File

	types   []Type
	methods []*IMethod
}

var (
	_ Type        = (*Interface)(nil)
	_ ArrayType   = (*Interface)(nil)
	_ assignsFrom = (*Interface)(nil)
	_ TypeMethods = (*Interface)(nil)
	_ typeSet     = (*Interface)(nil)
)

// NewInterface returns a new type set given a set of types.
func NewInterface(src *ast.InterfaceType, types []Type, meths []*IMethod) *Interface {
	if src == nil {
		src = &ast.InterfaceType{}
	}
	iface := &Interface{
		BaseType: BaseType[*ast.InterfaceType]{Src: src},
		types:    types,
		methods:  meths,
	}
	for _, meth := range meths {
		if meth.IFace == nil {
			meth.IFace = iface
		}
	}
	return iface
}

// Types returns a copy of the type terms declared in the interface.
func (s *Interface) Types() []Type {
	return slices.Clone(s.types)
}

// IMethods returns a copy of the methods declared in the interface.
func (s *Interface) IMethods() []*IMethod {
	return slices.Clone(s.methods)
}

// InterfaceOf returns the underlying *Interface for interface types (including
// *NamedType chains and *errorType), returning (nil, false) for
// *GenericTypeParam, atomic arrays, unresolved named types, and non-interfaces.
func InterfaceOf(typ Type) (*Interface, bool) {
	for {
		switch t := typ.(type) {
		case *Interface:
			if t == nil {
				return nil, false
			}
			return t, true
		case *errorType:
			if t == nil {
				return nil, false
			}
			return &t.iface, true
		case *NamedType:
			if t == nil || t.Underlying == nil {
				return nil, false
			}
			typ = t.Underlying.Val()
		default:
			return nil, false
		}
	}
}

func (*Interface) node()      {}
func (*Interface) arrayType() {}

// Rank of the array.
func (*Interface) Rank() ArrayRank { return scalarRank }

// DataType returns the type of the element.
func (s *Interface) DataType() Type {
	return s
}

// ArrayType returns the source code defining the type.
// Always returns nil.
func (s *Interface) ArrayType() ast.Expr {
	return s.BaseType.Src
}

// Kind returns the scalar kind.
func (s *Interface) Kind() irkind.Kind { return irkind.Interface }

// Refer returns an AST expression referencing the interface type from file.
func (s *Interface) Refer(file *File) ast.Expr {
	if len(s.types) == 0 && len(s.methods) == 0 {
		if s.Src != nil {
			return &ast.InterfaceType{
				Methods: &ast.FieldList{Opening: 1, Closing: 1},
			}
		}
		return &ast.Ident{Name: "any"}
	}
	var fields []*ast.Field
	if len(s.types) > 0 {
		union := s.types[0].Refer(file)
		for _, typ := range s.types[1:] {
			union = &ast.BinaryExpr{
				X:  union,
				Op: token.OR,
				Y:  typ.Refer(file),
			}
		}
		fields = append(fields, &ast.Field{Type: union})
	}
	for _, meth := range s.methods {
		fields = append(fields, &ast.Field{
			Names: []*ast.Ident{meth.NameDef()},
			Type:  meth.FType.Refer(file),
		})
	}
	return &ast.InterfaceType{
		Methods: &ast.FieldList{List: fields},
	}
}

// Equal returns true if other is the exact same type set.
func (s *Interface) Equal(tpcmp TypeEval, target Type) (bool, error) {
	targetSet, ok := target.(*Interface)
	if !ok {
		return false, nil
	}
	if s == targetSet {
		return true, nil
	}
	if len(s.types) != len(targetSet.types) {
		return false, nil
	}
	for i, typ := range s.types {
		ok, err := typ.Equal(tpcmp, targetSet.types[i])
		if err != nil {
			err = fmt.Errorf("cannot compare type set %s to %s: %w", s.ReferString(tpcmp.File()), targetSet.ReferString(tpcmp.File()), err)
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// AssignableTo reports whether a value of the type can be assigned to another.
func (s *Interface) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	if targetSet, ok := target.(*Interface); ok {
		return targetSet.assignableFrom(tpcmp, s)
	}
	for _, typ := range s.types {
		ok, err := typ.AssignableTo(tpcmp, target)
		if !ok || err != nil {
			return false, err
		}
	}
	return len(s.types) > 0, nil
}

func (s *Interface) buildTypeSet() []Type {
	if len(s.types) == 0 {
		return []Type{s}
	}
	var set []Type
	for _, tp := range s.types {
		set = append(set, buildTypeSet(tp)...)
	}
	return set
}

func isContained(tpcmp TypeEval, set []Type, tp Type) (bool, error) {
	for _, tpInSet := range set {
		var isEq bool
		var err error
		if irkind.IsNumber(tp.Kind()) {
			isEq, err = tp.AssignableTo(tpcmp, tpInSet)
		} else {
			isEq, err = tp.Equal(tpcmp, tpInSet)
		}
		if err != nil {
			return false, err
		}
		if isEq {
			return true, nil
		}
	}
	return false, nil
}

func (s *Interface) checkTypesAssignableFrom(tpcmp TypeEval, source Type) (bool, error) {
	targetSet := s.buildTypeSet()
	if len(s.types) == 0 {
		return true, nil
	}
	if arr, ok := source.(ArrayType); ok && s.hasCapability(IsDataType) {
		eq, err := arr.Rank().Equal(tpcmp, scalarRank)
		if err != nil || !eq {
			return eq, err
		}
		source = simplifyType(arr.DataType(), false)
	}
	srcSet := buildTypeSet(source)
	// Check that all the types in the source are contained in the target.
	for _, src := range srcSet {
		isIn, err := isContained(tpcmp, targetSet, src)
		if err != nil || !isIn {
			return false, err
		}
	}
	return true, nil
}

// Instantiate the interface.
func (s *Interface) Instantiate(Fetcher, Instantiator) (Type, bool) {
	return s, true
}

type toString func(file *File) string

func checkHasMethod(tpcmp TypeEval, ifaceName toString, source *NamedType, imeth *IMethod) (bool, error) {
	methName := imeth.Name()
	meth := MethodByName(source, methName)
	if meth == nil {
		from := tpcmp.File()
		return false, CompileErrorF("%s does not implement %s (missing method %s)", source.ReferString(from), ifaceName(from), methName)
	}
	eq, err := meth.FuncType().equalParamsResults(tpcmp, imeth.FType)
	if err != nil {
		return false, err
	}
	if !eq {
		from := tpcmp.File()
		return false, CompileErrorF("%s does not implement %s (wrong type for method %s)\n\thave %s\n\twant %s", source.ReferString(from), ifaceName(from), methName, meth.FuncType().sourceSignature(from, imeth.NameDef().Name, true, false), imeth.SourceSignature(from))
	}
	return true, nil
}

func (s *Interface) checkImplement(tpcmp TypeEval, source Type, ifaceName toString) (bool, error) {
	named, ok := source.(*NamedType)
	if !ok {
		return len(s.methods) == 0, nil
	}
	for _, method := range s.methods {
		ok, err := checkHasMethod(tpcmp, ifaceName, named, method)
		if !ok || err != nil {
			return ok, err
		}
	}
	return true, nil
}

func (s *Interface) assignableFromWithName(tpcmp TypeEval, source Type, name toString) (bool, error) {
	typeOk, err := s.checkTypesAssignableFrom(tpcmp, source)
	if err != nil {
		return false, err
	}
	methodOk, err := s.checkImplement(tpcmp, source, name)
	if err != nil {
		return false, err
	}
	return typeOk && methodOk, nil
}

func (s *Interface) assignableFrom(tpcmp TypeEval, source Type) (bool, error) {
	return s.assignableFromWithName(tpcmp, source, s.ReferString)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (s *Interface) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	if _, ok := target.(*Interface); ok {
		return s.Equal(tpcmp, target)
	}
	for _, typ := range s.types {
		ok, err := typ.ConvertibleTo(tpcmp, target)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// Unroll the type.
func (s *Interface) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Src, true
}

// Methods returns the list of methods available for the interface.
func (s *Interface) Methods() []PkgFunc {
	methods := make([]PkgFunc, len(s.methods))
	for i, meth := range s.methods {
		methods[i] = meth
	}
	return methods
}

// File owning the function.
func (s *Interface) File() *File {
	return s.FFile
}

// Specialise a type to a given target.
func (s *Interface) Specialise(Specialiser) (Type, bool) {
	return s, true
}

// UnifyWith recursively unifies a type parameters with types.
func (*Interface) UnifyWith(unifier Unifier, typ Type) bool {
	return true
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *Interface) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

// Visit traverses the interface type and its methods.
func (s *Interface) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	for _, meth := range s.methods {
		meth.Visit(f)
	}
}

var anyType = &Interface{}

// AnyType returns the type for the keyword any.
func AnyType() Type {
	return anyType
}
