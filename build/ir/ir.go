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

// Package ir is the GX Intermediate Representation (IR) tree.
// The tree is built by the GX builder
// [google3/third_party/gxlang/gx/build/builder/builder]
// from GX source code.
//
// The structure and semantic is modeled after the go/ast package.
package ir

import (
	"fmt"
	"go/token"
	"iter"
	"maps"
	"math/big"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/ir/annotations"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/src/gx/ast"
)

// ----------------------------------------------------------------------------
// Types of node in the tree.
type (
	// IR in the tree.
	IR interface {
		// node marks a structure as a node structure.
		// It prevents external implementations of the interface.
		// It prevents using arbitrary structure in this package to be used as nodes.
		node()
	}

	// Finder inspects IR objects and their half-open source spans [start, end).
	// If Consider returns true, Visit traverses child nodes within that span.
	Finder interface {
		Consider(node IR, start, end token.Pos) bool
	}

	// Node is a node with a position in GX source code.
	Node interface {
		IR
		Node() ast.Node
		Visit(Finder)
	}

	// Storage is a node that can store a value.
	// (e.g. a field in a function)
	Storage interface {
		Node
		storage()
		Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool)
		NameDef() *ast.Ident
		Same(Storage) bool
		Type() Type
	}

	// StorageWithFile is a storage defined at the file and package level.
	StorageWithFile interface {
		Storage
		// File owning the storage.
		File() *File
	}

	// StorageWithValue is a storage to which a value has been assigned to.
	// (e.g. a variable that has been defined)
	StorageWithValue interface {
		storageValue()
		Storage
		// Value returns the value stored given the expression pointing to the storage.
		Value(Expr) Expr
	}

	// Value is a value used by the compiler. It can be any thing with a type (package, constant, ...).
	// This is a superset of Expr.
	Value interface {
		Node
		Type() Type
	}

	// WithStore is an expression which points to a storage.
	WithStore interface {
		Store() Storage
	}
)

// ----------------------------------------------------------------------------
// Types definition.
type (
	// Type of a value.
	Type interface {
		StringDefiner
		StringReferer
		StorageWithValue

		// Refer returns a source expression to refer to the type.
		Refer(*File) ast.Expr

		// Kind of the type.
		Kind() irkind.Kind

		// Equal returns true if other is the same type.
		Equal(TypeEval, Type) (bool, error)

		// AssignableTo reports whether a value of the type can be assigned to another.
		AssignableTo(TypeEval, Type) (bool, error)

		// ConvertibleTo reports whether a value of the type can be converted to another
		// (using static type casting).
		ConvertibleTo(TypeEval, Type) (bool, error)

		// Specialise a type to a given target.
		Specialise(Specialiser) (Type, bool)

		// UnifyWith recursively unifies a type parameters with types.
		UnifyWith(Unifier, Type) bool

		// Instantiate computes a type as concrete as possible.
		// (e.g. the array [f()]float32 returns an array [result of f]float32)
		Instantiate(Fetcher, Instantiator) (Type, bool)

		// IndexForVarArgs returns a type specific to a given index in varargs.
		IndexForVarArgs(ErrSource, int) (Type, bool)
	}

	// TypeMethods is a type which provides a set of methods (e.g. an interface).
	TypeMethods interface {
		Type
		// Methods available with the type.
		Methods() []PkgFunc
	}

	// Zeroer is a type able to create a zero value of the type as an expression.
	Zeroer interface {
		Type
		Zero() Expr
	}

	// SlicerType is a type supporting slice operations:
	// (e.g. slicerType[i])
	SlicerType interface {
		Type
		// ElementType returns the type of an element, that is the type
		// returned by a slice at the top level. For example:
		// float32[2][3][4] returns float32[3][4]
		// If the number of axis is 0, nil is returned.
		ElementType() (Type, bool)
	}

	// ArrayType is a type with a rank.
	ArrayType interface {
		arrayType()

		Zeroer
		Node
		SlicerType

		// ArrayType returns the source code defining the array type.
		// May be nil.
		ArrayType() ast.Expr

		// Rank returns the rank of the array,
		// that is, a list of the array's axes.
		Rank() ArrayRank

		// DataType returns the element type of the array.
		DataType() Type
	}

	// assignsFrom allows types to control how they are assigned to; other types may opt to use this
	// logic when present (but aren't currently required to).
	assignsFrom interface {
		// assignableFrom reports whether a value of some type can be assigned to the receiver.
		assignableFrom(TypeEval, Type) (bool, error)
	}

	// convertsFrom allows types to control how they are converted to; other types may opt to use this
	// logic when present (but aren't currently required to).
	convertsFrom interface {
		// convertibleFrom reports whether a value of some type can be converted to the receiver.
		convertibleFrom(TypeEval, Type) (bool, error)
	}

	// NamedType defines a new type from an existing type.
	NamedType struct {
		BaseType[ast.Expr]

		Src    *ast.TypeSpec
		FFile  *File
		origin *NamedType

		GenParams  GenericParams
		Underlying *TypeValExpr

		Meths []PkgFunc
	}

	// InterfaceType defines the type of an interface.
	InterfaceType struct {
		BaseType[ast.Expr]
	}

	// SliceType defines the type for a slice.
	SliceType struct {
		BaseType[ast.Expr]

		DType *TypeValExpr
		Rank  int
	}

	// arrayType defines the type of an array from code.
	arrayType struct {
		BaseType[ast.Expr]

		DTypeF Type
		RankF  ArrayRank
	}

	// BuiltinType is an opaque type maintained by the backend.
	// These are the only atomic types that can have a state.
	BuiltinType struct {
		BaseType[ast.Expr]

		Impl any
	}

	// TupleType is the type of the result of a function that returns more than one value.
	TupleType struct {
		BaseType[ast.Expr]

		Types []Type
	}
)

var (
	_ StorageWithValue = (*NamedType)(nil)
	_ TypeMethods      = (*NamedType)(nil)
	_ GenericType      = (*NamedType)(nil)
	_ typeSet          = (*NamedType)(nil)
	_ Zeroer           = (*NamedType)(nil)
	_ Type             = (*InterfaceType)(nil)
	_ SlicerType       = (*SliceType)(nil)
	_ Type             = (*TupleType)(nil)
	_ ArrayType        = (*arrayType)(nil)
)

// DefaultFloatType is the default type used for a scalar.
var DefaultFloatType = Float32Type()

var (

	// DefaultIntType is the default type used for an integer.
	DefaultIntType = TypeFromKind(irkind.Int64)
)

// Int is the default integer for indices, for loops, etc.
// It needs to match DefaultIntKind above
type Int = int

func (*TupleType) node() {}

// Refer to the function type.
func (s *TupleType) Refer(file *File) ast.Expr {
	return s.Src
}

// Kind returns the scalar kind.
func (s *TupleType) Kind() irkind.Kind { return irkind.Tuple }

func (s *TupleType) apply(tpcmp TypeEval, target Type, f func(Type, TypeEval, Type) (bool, error)) (bool, error) {
	targetTuple, ok := target.(*TupleType)
	if !ok {
		return false, nil
	}
	if len(s.Types) != len(targetTuple.Types) {
		return false, nil
	}
	for n, typ := range s.Types {
		ok, err := f(typ, tpcmp, targetTuple.Types[n])
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// Equal returns true if other is the same type.
func (s *TupleType) Equal(tpcmp TypeEval, target Type) (bool, error) {
	return s.apply(tpcmp, target, (Type).Equal)
}

// AssignableTo reports whether a value of the type can be assigned to another.
func (s *TupleType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.apply(tpcmp, target, (Type).AssignableTo)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting). Always returns false.
func (s *TupleType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.apply(tpcmp, target, (Type).ConvertibleTo)
}

// Instantiate a function type.
func (s *TupleType) Instantiate(Fetcher, Instantiator) (Type, bool) {
	return s, true
}

// Unroll the type.
func (s *TupleType) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.Src, "%T does not support unrolling", s)
}

// Specialise the tuple type.
func (s *TupleType) Specialise(Specialiser) (Type, bool) {
	tps := make([]Type, len(s.Types))
	return &TupleType{
		BaseType: s.BaseType,
		Types:    tps,
	}, true
}

// Value returns a value pointing to the receiver.
func (s *TupleType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// DefineString returns a reference to the type given a file context.
func (s *TupleType) DefineString(from *File) string {
	ss := make([]string, len(s.Types))
	for i, typ := range s.Types {
		ss[i] = typ.DefineString(from)
	}
	return fmt.Sprintf("(%s)", strings.Join(ss, ", "))
}

// ReferString returns a reference to the type given a file context.
func (s *TupleType) ReferString(from *File) string {
	return s.DefineString(from)
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *TupleType) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

// Visit considers the tuple type AST node.
func (s *TupleType) Visit(f Finder) {
	considerNode(f, s, s.Src)
}

func (*InterfaceType) node() {}

// Refer to the function type.
func (s *InterfaceType) Refer(file *File) ast.Expr {
	return s.Src
}

// Kind returns the interface kind.
func (s *InterfaceType) Kind() irkind.Kind { return irkind.Interface }

// Equal returns true if other is the same type.
func (s *InterfaceType) Equal(TypeEval, Type) (bool, error) { return false, nil }

// AssignableTo reports whether a value of the type can be assigned to another.
// Always returns false.
func (s *InterfaceType) AssignableTo(TypeEval, Type) (bool, error) {
	return false, nil
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting). Always returns false.
func (s *InterfaceType) ConvertibleTo(TypeEval, Type) (bool, error) {
	return false, nil
}

// Instantiate a function type.
func (s *InterfaceType) Instantiate(ev Fetcher, spec Instantiator) (Type, bool) {
	return s, true
}

// Value returns a value pointing to the receiver.
func (s *InterfaceType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// Unroll the type.
func (s *InterfaceType) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.Src, "%T does not support unrolling", s)
}

// DefineString representation of the type.
func (s *InterfaceType) DefineString(*File) string { return s.Kind().String() }

// ReferString returns a reference to the type given a file context.
func (s *InterfaceType) ReferString(*File) string { return s.Kind().String() }

// Specialise a type to a given target.
func (s *InterfaceType) Specialise(Specialiser) (Type, bool) {
	return s, true
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *InterfaceType) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

// Visit considers the interface type AST node.
func (s *InterfaceType) Visit(f Finder) {
	considerNode(f, s, s.Src)
}

// IsValid returns true if the type is valid.
func IsValid(tp Type) bool {
	return tp.Kind() != irkind.Invalid
}

func (*BuiltinType) node() {}

// Refer to the function type.
func (s *BuiltinType) Refer(file *File) ast.Expr {
	return s.Src
}

// Kind returns the scalar kind.
func (s *BuiltinType) Kind() irkind.Kind { return irkind.Builtin }

// Equal returns true if other is the same type.
func (s *BuiltinType) Equal(_ TypeEval, other Type) (bool, error) {
	otherT, ok := other.(*BuiltinType)
	if !ok {
		return false, nil
	}
	return s.Impl == otherT.Impl, nil
}

// AssignableTo reports if the type can be assigned to other.
func (s *BuiltinType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.Equal(tpcmp, target)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (s *BuiltinType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.Equal(tpcmp, target)
}

// Instantiate a function type.
func (s *BuiltinType) Instantiate(Fetcher, Instantiator) (Type, bool) {
	return s, true
}

// Value returns a value pointing to the receiver.
func (s *BuiltinType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// DefineString returns the GX source code to define the type.
func (s *BuiltinType) DefineString(from *File) string {
	return s.ReferString(from)
}

// ReferString returns the GX source to refer to the type.
func (s *BuiltinType) ReferString(*File) string {
	return fmt.Sprint(s.Impl)
}

// Specialise a type to a given target.
func (s *BuiltinType) Specialise(Specialiser) (Type, bool) {
	return s, true
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *BuiltinType) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

// Visit considers the builtin type AST node.
func (s *BuiltinType) Visit(f Finder) {
	considerNode(f, s, s.Src)
}

var (
	zero      = &NumberInt{Src: &ast.BasicLit{Value: "0"}, Val: big.NewInt(0)}
	zeroFloat = &NumberFloat{Src: &ast.BasicLit{Value: "0.0"}, Val: big.NewFloat(0)}
)

// Kind of the underlying type.
func (s *NamedType) Kind() irkind.Kind { return s.Underlying.Val().Kind() }

func referInFile(from, defFile *File, name *ast.Ident) ast.Expr {
	if from == nil || defFile == nil || defFile.Package == from.Package {
		return name
	}
	return &ast.SelectorExpr{
		X:   referPackage(from, defFile.Package, defFile.Package.Name),
		Sel: name,
	}
}

// Refer returns an AST expression referencing the named type from file.
func (s *NamedType) Refer(file *File) ast.Expr {
	ref := referInFile(file, s.FFile, s.Src.Name)
	var args []ast.Expr
	for _, genericValue := range s.GenParams.Values {
		if genericValue == nil {
			continue
		}
		args = append(args, genericValue.Value().Refer(file))
	}
	switch len(args) {
	case 0:
		return ref
	case 1:
		return &ast.IndexExpr{
			X:     ref,
			Index: args[0],
		}
	default:
		return &ast.IndexListExpr{
			X:       ref,
			Indices: args,
		}
	}
}

// Equal returns true if other is the same type.
func (s *NamedType) Equal(tpcmp TypeEval, other Type) (bool, error) {
	otherT, ok := other.(*NamedType)
	if !ok {
		return false, nil
	}
	if s == otherT {
		return true, nil
	}
	if s.FullName() != otherT.FullName() {
		return false, nil
	}
	return s.GenParams.Equal(tpcmp, &otherT.GenParams)
}

// OriginNamed returns the original named type before any specialisation.
func (s *NamedType) OriginNamed() *NamedType {
	if s.origin == nil {
		return s
	}
	return s.origin
}

// Origin generic type.
func (s *NamedType) Origin() GenericType {
	return s.OriginNamed()
}

// Generics returns the generic values.
func (s *NamedType) Generics() *GenericParams {
	return &s.GenParams
}

var _ SpecialisableType = (*NamedType)(nil)

func (*NamedType) specialisableType() {}

// AssignableTo reports if the type can be assigned to other.
func (s *NamedType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	if s.Same(target) {
		return true, nil
	}
	if target.Kind() == irkind.Interface {
		if target, ok := target.(assignsFrom); ok {
			return target.assignableFrom(tpcmp, s)
		}
	}
	return s.Equal(tpcmp, target)
}

// AssignableFrom reports whether a given source type is assignable to a named type.
func (s *NamedType) assignableFrom(tpcmp TypeEval, source Type) (bool, error) {
	if eq, err := s.Equal(tpcmp, source); eq || err != nil {
		return eq, err
	}
	under := Underlying(s)
	underIFace, isIFace := under.(*Interface)
	if isIFace {
		return underIFace.assignableFromWithName(tpcmp, source, s.ReferString)
	}
	if target, ok := under.(assignsFrom); ok {
		return target.assignableFrom(tpcmp, source)
	}
	return false, nil
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (s *NamedType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	typeSet, ok := Underlying(s.Underlying.Val()).(*Interface)
	if ok {
		return typeSet.ConvertibleTo(tpcmp, target)
	}
	switch targetT := target.(type) {
	case *NamedType:
		return s.Equal(tpcmp, targetT)
	case *GenericTypeParam:
		return s.ConvertibleTo(tpcmp, targetT.Type())
	}
	return s.Underlying.Val().ConvertibleTo(tpcmp, target)
}

func (s *NamedType) convertibleFrom(tpcmp TypeEval, source Type) (bool, error) {
	return source.ConvertibleTo(tpcmp, s.Underlying.Val())
}

// Instantiate the named type.
func (s *NamedType) Instantiate(_ Fetcher, spec Instantiator) (Type, bool) {
	return s.Specialise(spec)
}

// FullName returns the full name of the type, that is the full package path and the type name.
func (s *NamedType) FullName() string {
	return s.FFile.Package.Path() + "." + s.Name()
}

// Node returns the node in the AST tree.
func (s *NamedType) Node() ast.Node { return s.Src }

// Name of the type.
func (s *NamedType) Name() string {
	return s.NameDef().Name
}

// Methods returns the list of methods provided by the named type.
func (s *NamedType) Methods() []PkgFunc {
	origin := s.OriginNamed()
	if len(origin.Meths) > 0 {
		// Methods attached to the type using the func notation.
		return origin.Meths
	}
	if s.Underlying != nil {
		iface, ok := Underlying(s).(*Interface)
		if ok {
			// Methods coming from an interface definition.
			return iface.Methods()
		}
	}
	// No methods.
	return nil
}

// Unroll the type.
func (s *NamedType) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.Src, "%T does not support unrolling", s)
}

// NameDef returns the name defining the storage.
func (s *NamedType) NameDef() *ast.Ident {
	return s.Src.Name
}

// Type returns the type of an expression.
func (s *NamedType) Type() Type {
	return MetaType()
}

// Value assigned to the constant.
func (s *NamedType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// Zero returns a zero value of the named type built from the zero value of its underlying type.
// Returns nil if the underlying type does not support zero values.
func (s *NamedType) Zero() Expr {
	zeroer, ok := Underlying(s).(Zeroer)
	if !ok {
		return nil
	}
	x := zeroer.Zero()
	// Literals and number casts take the named type directly
	// (as built by the compiler when such expressions are assigned to a named type).
	// Other expressions are casted to the named type.
	switch xT := x.(type) {
	case nil:
		return nil
	case *StructLitExpr:
		lit := *xT
		lit.Typ = s
		return &lit
	case *NumberCastExpr:
		cst := *xT
		cst.Typ = s
		return &cst
	}
	return &CastExpr{
		Src: &ast.CallExpr{},
		Typ: s,
		X:   x,
	}
}

// Same returns true if the other storage is this storage.
func (s *NamedType) Same(o Storage) bool {
	return Storage(s) == o
}

// DefineString returns the GX code source of the receiver.
func (s *NamedType) DefineString(from *File) string {
	name := s.ReferString(from)
	if s.GenParams.Fields != nil && s.GenParams.Fields.Len() > 0 {
		name += "[" + s.GenParams.Fields.SourceString(from) + "]"
	}
	return name
}

// ReferString returns a reference to the type given a file context.
func (s *NamedType) ReferString(from *File) string {
	name := s.Name()
	if s.FFile != nil && s.FFile.Package != nil && (from == nil || s.FFile.Package != from.Package) {
		name = s.FFile.Package.Name.Name + "." + name
	}
	var args []string
	for _, genericValue := range s.GenParams.Values {
		if genericValue != nil {
			args = append(args, genericValue.Value().SourceString(from))
		}
	}
	if len(args) > 0 {
		name += "[" + strings.Join(args, ", ") + "]"
	}
	return name
}

// SpecialiseNamed specialises a named type.
func (s *NamedType) SpecialiseNamed(spec Specialiser) (*NamedType, bool) {
	origin := s.OriginNamed()
	if origin.GenParams.Fields.Len() == 0 {
		return s, true
	}
	result := *s
	result.origin = origin
	var genericsOk, underlyingOk bool
	result.GenParams, genericsOk = s.GenParams.Specialise(spec, spec.Target() == s)
	result.Underlying, underlyingOk = s.Underlying.Specialise(spec)
	if structType, isStruct := Underlying(result.Underlying.Val()).(*StructType); isStruct {
		structType.GenParams = &result.GenParams
	}
	return &result, genericsOk && underlyingOk
}

// Specialise a type to a given target.
func (s *NamedType) Specialise(spec Specialiser) (Type, bool) {
	return s.SpecialiseNamed(spec)
}

// UnifyWith recursively unifies a type parameters with types.
func (s *NamedType) UnifyWith(uni Unifier, typ Type) bool {
	return s.Underlying.Val().UnifyWith(uni, Underlying(typ))
}

// File returns the file declaring the type.
func (s *NamedType) File() *File {
	return s.FFile
}

// Package returns the package to which the type belongs to.
func (s *NamedType) Package() *Package {
	return s.FFile.Package
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *NamedType) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

func (s *NamedType) buildTypeSet() []Type {
	return buildTypeSet(s.Underlying.val)
}

// Visit traverses the named type's generic parameter values.
func (s *NamedType) Visit(f Finder) {
	for _, gv := range s.GenParams.Values {
		if gv != nil {
			gv.Value().Visit(f)
		}
	}
}

func (s *NamedType) visitDecl(f Finder, start, end token.Pos) {
	if f.Consider(s, start, end) {
		s.GenParams.Fields.Visit(f)
		s.Underlying.visitWithAST(f, s.Src.Type)
	}
	for _, meth := range s.Meths {
		meth.Visit(f)
	}
}

// Underlying returns the underlying type of a type.
func Underlying(typ Type) Type {
	typ = simplifyType(typ, false)
	switch typT := typ.(type) {
	case *NamedType:
		return Underlying(typT.Underlying.Val())
	default:
		return typ
	}
}

func (*SliceType) node() {}

// Kind returns the slide kind.
func (s *SliceType) Kind() irkind.Kind { return irkind.Slice }

// Refer returns an AST expression referencing the slice type from file.
func (s *SliceType) Refer(file *File) ast.Expr {
	elem := s.DType.Val().Refer(file)
	for range s.Rank {
		elem = &ast.ArrayType{Elt: elem}
	}
	return elem
}

// Equal returns true if other is the same type.
func (s *SliceType) Equal(tpcmp TypeEval, other Type) (bool, error) {
	otherT, ok := other.(*SliceType)
	if !ok {
		return false, nil
	}
	if s.Rank != otherT.Rank {
		return false, nil
	}
	return otherT.DType.Val().Equal(tpcmp, s.DType.Val())
}

// AssignableTo reports if the type can be assigned to other.
func (s *SliceType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.Equal(tpcmp, target)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (s *SliceType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	return s.Equal(tpcmp, Underlying(target))
}

// Instantiate a function type.
func (s *SliceType) Instantiate(ev Fetcher, spec Instantiator) (Type, bool) {
	dtype, dtypeOk := s.DType.Instantiate(ev, spec)
	return &SliceType{
		BaseType: s.BaseType,
		DType:    dtype,
		Rank:     s.Rank,
	}, dtypeOk
}

// Value returns a value pointing to the receiver.
func (s *SliceType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// Node returns the node in the AST tree.
func (s *SliceType) Node() ast.Node { return s.Src }

// ElementType returns the type of an element in that slice.
func (s *SliceType) ElementType() (Type, bool) {
	if s.Rank <= 0 {
		return InvalidType(), false
	}
	if s.Rank == 1 {
		return s.DType.Val(), true
	}
	return &SliceType{
		BaseType: s.BaseType,
		DType:    s.DType,
		Rank:     s.Rank - 1,
	}, true
}

func (s *SliceType) rankString(dtype string) string {
	rank := "[?]"
	if s.Rank > 0 {
		rank = strings.Repeat("[]", s.Rank)
	}
	return rank + dtype
}

// DefineString returns a reference to the type given a file context.
func (s *SliceType) DefineString(from *File) string {
	dtype := "unknown"
	if s.DType != nil {
		dtype = s.DType.SourceString(from)
	}
	return s.rankString(dtype)
}

// ReferString returns a reference to the type given a file context.
func (s *SliceType) ReferString(from *File) string {
	return s.DefineString(from)
}

// Specialise a type to a given target.
func (s *SliceType) Specialise(spec Specialiser) (Type, bool) {
	dtype, ok := s.DType.Specialise(spec)
	return &SliceType{
		BaseType: s.BaseType,
		DType:    dtype,
		Rank:     s.Rank,
	}, ok
}

// UnifyWith recursively unifies a type parameters with types.
func (s *SliceType) UnifyWith(uni Unifier, typ Type) bool {
	other, ok := typ.(*SliceType)
	if !ok {
		return true
	}
	return s.DType.Val().UnifyWith(uni, other.DType.Val())
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *SliceType) IndexForVarArgs(ErrSource, int) (Type, bool) {
	return s, true
}

// Visit traverses the slice type and its element type.
func (s *SliceType) Visit(f Finder) {
	if !considerNode(f, s, s.Src) {
		return
	}
	s.DType.Visit(f)
}

func (*arrayType) node()      {}
func (*arrayType) arrayType() {}

// NewArrayType returns a new array from a data type and a rank.
func NewArrayType(src ast.Expr, dtype Type, rank ArrayRank) ArrayType {
	if dtype == nil {
		dtype = UnknownType()
	}
	if rank == nil {
		rank = &RankInfer{}
	}
	return &arrayType{
		BaseType: BaseType[ast.Expr]{Src: src},
		DTypeF:   dtype,
		RankF:    rank,
	}
}

// Kind returns the tensor kind.
func (s *arrayType) Kind() irkind.Kind {
	if s.DTypeF.Kind() == irkind.Invalid || s.RankF == nil {
		return irkind.Invalid
	}
	if s.RankF.IsAtomic() {
		return s.DTypeF.Kind()
	}
	return irkind.Array
}

// Refer returns an AST expression referencing the array type from file.
func (s *arrayType) Refer(file *File) ast.Expr {
	dtype := s.DTypeF.Refer(file)
	rank := s.RankF.Refer(file)
	if rank == nil {
		return dtype
	}
	arr, ok := rank.(*ast.ArrayType)
	if !ok {
		return &ast.ArrayType{
			Len: rank,
			Elt: dtype,
		}
	}
	cur := arr
	for cur.Elt != nil {
		cur = cur.Elt.(*ast.ArrayType)
	}
	cur.Elt = dtype
	return arr
}

// ElementType returns the type of the element with rank-1.
func (s *arrayType) ElementType() (Type, bool) {
	subRank, ok := s.RankF.SubRank()
	if !ok {
		return InvalidType(), false
	}
	if s.RankF.IsAtomic() {
		return s.DTypeF, true
	}
	return &arrayType{
		BaseType: BaseType[ast.Expr]{
			Src: &ast.ArrayType{},
		},
		DTypeF: s.DTypeF,
		RankF:  subRank,
	}, true
}

// DataType returns the type of the data stored in the array.
func (s *arrayType) DataType() Type { return s.DTypeF }

// Rank of the array.
func (s *arrayType) Rank() ArrayRank { return s.RankF }

func (s *arrayType) assignableToArray(tpcmp TypeEval, other ArrayType) (bool, error) {
	dtypeEq, err := AssignableTo(tpcmp, s.DataType(), other.DataType())
	if !dtypeEq || err != nil {
		return dtypeEq, err
	}
	return s.Rank().AssignableTo(tpcmp, other.Rank())
}

func equalArray(tpcmp TypeEval, s ArrayType, other ArrayType) (bool, error) {
	rankEq, err := s.Rank().Equal(tpcmp, other.Rank())
	if !rankEq || err != nil {
		return rankEq, err
	}
	return s.DataType().Equal(tpcmp, other.DataType())
}

// Equal returns true if other is the same type.
func (s *arrayType) Equal(tpcmp TypeEval, other Type) (bool, error) {
	otherT, ok := other.(ArrayType)
	if !ok {
		return false, nil
	}
	return equalArray(tpcmp, s, otherT)
}

func (s *arrayType) assignableFrom(tpcmp TypeEval, x Type) (bool, error) {
	if IsUnknown(x) {
		return true, nil
	}
	arrayType, isArrayType := x.(ArrayType)
	if isArrayType {
		return s.assignableToArray(tpcmp, arrayType)
	}
	eq, err := s.RankF.Equal(tpcmp, scalarRank)
	// NOMUTANTS(LCR): Rank.Equal returns eq=false on error; keeping defensive err check.
	if err != nil || !eq {
		return eq, err
	}
	return AssignableTo(tpcmp, x, s.DataType())
}

// AssignableTo reports if the type can be assigned to other.
func (s *arrayType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	if targetSet, ok := target.(*Interface); ok {
		return targetSet.assignableFrom(tpcmp, s)
	}
	targetT, ok := target.(ArrayType)
	if !ok {
		return false, nil
	}
	if targetT.Rank().IsAtomic() {
		return equalArray(tpcmp, s, targetT)
	}
	return s.assignableToArray(tpcmp, targetT)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (s *arrayType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	target = Underlying(target)
	targetT, ok := target.(ArrayType)
	if !ok {
		return false, nil
	}
	if targetT.Rank().IsAtomic() {
		return s.RankF.ConvertibleTo(tpcmp, scalarRank)
	}
	dtypeOk, err := s.DTypeF.ConvertibleTo(tpcmp, targetT.DataType())
	if !dtypeOk || err != nil {
		return dtypeOk, err
	}
	return s.RankF.ConvertibleTo(tpcmp, targetT.Rank())
}

// Specialise a type to a given target.
func (s *arrayType) Specialise(spec Specialiser) (Type, bool) {
	dtype, dtypeOk := s.DTypeF.Specialise(spec)
	rank, rankOk := s.RankF.Specialise(spec)
	return NewArrayType(s.Src, dtype, rank), dtypeOk && rankOk
}

// Instantiate a function type.
func (s *arrayType) Instantiate(ev Fetcher, spec Instantiator) (Type, bool) {
	dtype, dtypeOk := s.DTypeF.Instantiate(ev, spec)
	rank, rankOk := s.RankF.Instantiate(ev, spec)
	return NewArrayType(s.Src, dtype, rank), dtypeOk && rankOk
}

// UnifyWith recursively unifies a type parameters with types.
func (s *arrayType) UnifyWith(uni Unifier, typ Type) bool {
	other := ToArrayType(typ)
	if other == nil {
		return true
	}
	if !s.DTypeF.UnifyWith(uni, other.DataType()) {
		return false
	}
	return s.RankF.UnifyWith(uni, other.Rank())
}

// IndexForVarArgs returns a type specific to a given index in varargs.
func (s *arrayType) IndexForVarArgs(errsrc ErrSource, i int) (Type, bool) {
	rank, ok := s.RankF.IndexForVarArgs(errsrc, i)
	return NewArrayType(s.Src, s.DTypeF, rank), ok
}

// Value returns a value pointing to the receiver.
func (s *arrayType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), s)
}

// Node returns the node in the AST tree.
func (s *arrayType) Node() ast.Node { return s.ArrayType() }

// ArrayType returns the source code defining the type.
func (s *arrayType) ArrayType() ast.Expr {
	return s.Src
}

// Zero returns a zero literal of this type
func (s *arrayType) Zero() Expr {
	scalar := scalarZero(s.DataType())
	if s.RankF.IsAtomic() {
		return scalar
	}
	return &CastExpr{
		Src: &ast.CallExpr{},
		Typ: s,
		X:   scalar,
	}
}

func (s *arrayType) rankString(from *File, dtype string) string {
	rank := "[invalid]"
	if s.RankF != nil {
		rank = s.RankF.SourceString(from)
	}
	return rank + dtype
}

// ReferString returns the string representation of the node in an error message.
func (s *arrayType) ReferString(from *File) string {
	return s.DefineString(from)
}

// DefineString returns the GX source code of the node.
func (s *arrayType) DefineString(from *File) string {
	return s.rankString(from, s.DTypeF.ReferString(from))
}

func (s *arrayType) Visit(f Finder) {
	if s.Src == nil {
		return
	}
	s.RankF.Visit(f)
	visitTypeRef(f, s.DTypeF, arrayElementAST(s.Src))
}

// ----------------------------------------------------------------------------
// Package level declarations.
type (
	// Package is a GX package.
	Package struct {
		FSet  *token.FileSet
		Files map[string]*File

		Name *ast.Ident
		Dir  string

		Decls   *Declarations
		Runtime func() (PackageElement, error)
	}

	// Declarations in a package.
	Declarations struct {
		Package *Package

		Consts []*ConstSpec
		Funcs  []PkgFunc
		Types  []*NamedType
		Vars   []*VarSpec
	}

	// File represents a GX source file.
	File struct {
		Package *Package
		Src     *ast.File

		Imports []*ImportDecl
	}

	// FuncImpl is a builtin opaque function implementation provided by
	// a backend or a host language.
	//
	// For example, the function num.Concat is not implemented in GX
	// and directly provided by the backend.
	FuncImpl interface {
		// Name of the builtin function.
		Name() string

		// BuildFuncType builds the type of a function given how it is called.
		BuildFuncType(tpcmp TypeEval, call *FuncCallExpr) (*FuncType, error)

		// Implementation of the function, provided by the backend.
		Implementation() any
	}

	// Func is a callable GX function.
	Func interface {
		Node
		annotations.Annotated
		StringDefiner
		StringReferer

		// File owning the function.
		File() *File

		// Type of the function.
		// If the function is generic, then the type will have been inferred by the compiler from the
		// types passed as args. Note that both FuncType() and Type() must return the same underlying
		// value, though FuncType returns the concrete type.
		FuncType() *FuncType

		// Type of the function.
		Type() Type
	}

	// PkgFunc is a function declared at the package level.
	PkgFunc interface {
		pkgFunc()
		StorageWithValue
		Func

		New() PkgFunc

		// Name of the function.
		Name() string

		// Doc returns associated documentation or nil.
		Doc() *ast.CommentGroup

		// Type of the function.
		// If the function is generic, then the type will have been inferred by the compiler from the
		// types passed as args. Note that both FuncType() and Type() must return the same underlying
		// value, though FuncType returns the concrete type.
		// FuncType returns nil if the function needs the call to build its type.
		FuncType() *FuncType
	}

	// Statically assert that the Func and Expr interfaces are compatible.
	_ interface {
		Func
		Expr
	}

	// FuncDecl is a GX function declared at the package level.
	FuncDecl struct {
		FFile *File
		Src   *ast.FuncDecl
		FType *FuncType
		Body  *BlockStmt
		Anns  annotations.Annotations
	}

	// FuncBuiltin is a function provided by a backend.
	// The implementation is opaque to GX.
	FuncBuiltin struct {
		FFile *File
		Src   *ast.FuncDecl
		FType *FuncType
		Impl  FuncImpl
		Anns  annotations.Annotations
	}

	// FuncKeyword is a function implementing a GX keyword.
	FuncKeyword struct {
		ID   *ast.Ident
		Impl FuncImpl
	}

	// FuncLit is a function literal.
	FuncLit struct {
		Src   *ast.FuncLit
		FType *FuncType
		FFile *File
		Body  *BlockStmt
		Anns  annotations.Annotations
	}

	// VarExpr is a variable declaration name-value pair.
	VarExpr struct {
		Decl  *VarSpec
		VName *ast.Ident
		Typ   Type
		Val   Expr
	}

	// VarSpec declares a variable and, optionally, an initial value.
	VarSpec struct {
		FFile *File
		Src   *ast.ValueSpec
		TypeV Type
		Exprs []*VarExpr
		Call  CallExpr
	}

	// ConstExpr is a name,expr constant pair.
	ConstExpr struct {
		Decl *ConstSpec

		VName *ast.Ident
		Val   Expr
	}

	// ConstSpec declares a package constant.
	ConstSpec struct {
		FFile *File
		Src   *ast.ValueSpec
		Type  *TypeValExpr
		Exprs []*ConstExpr
	}
)

var (
	_ IR               = (*Package)(nil)
	_ IR               = (*ConstSpec)(nil)
	_ StorageWithValue = (*ConstExpr)(nil)
	_ StorageWithFile  = (*ConstExpr)(nil)
	_ IR               = (*VarSpec)(nil)
	_ Storage          = (*VarExpr)(nil)
	_ PkgFunc          = (*FuncBuiltin)(nil)
	_ Func             = (*FuncKeyword)(nil)
	_ Storage          = (*FuncKeyword)(nil)
	_ PkgFunc          = (*FuncDecl)(nil)
	_ Func             = (*FuncLit)(nil)
	_ PkgFunc          = (*Macro)(nil)
	_ Expr             = (*FuncLit)(nil)
	_ WithStore        = (*FuncLit)(nil)
	_ StorageWithValue = (*FuncLit)(nil)
)

func (*Package) node() {}

// File returns the AST tree given a file name.
// Return nil if the name does not match any file.
// If the name is empty, returns the first file (in alphabetical order).
func (pkg *Package) File(name string) *File {
	if len(pkg.Files) == 0 {
		return nil
	}
	if name == "" {
		names := slices.Sorted(maps.Keys(pkg.Files))
		name = names[0]
	}
	return pkg.Files[name]
}

// Path of the package as it would be imported from another package.
func (pkg *Package) Path() string {
	return path.Join(pkg.Dir, pkg.Name.Name)
}

// TypeByName returns a type defined in the package given its name.
// Returns nil if the type could not be found.
func (decls *Declarations) TypeByName(name string) *NamedType {
	for _, tp := range decls.Types {
		if tp.Name() == name {
			return tp
		}
	}
	return nil
}

// IsExported returns true if a name is exported
// (the first letter is capitalized).
func IsExported(name string) bool {
	if len(name) == 0 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(first)
}

// ExportedFuncs returns the list of exported functions of a package.
func (pkg *Package) ExportedFuncs() iter.Seq[PkgFunc] {
	return func(yield func(PkgFunc) bool) {
		for _, fn := range pkg.Decls.Funcs {
			if !IsExported(fn.Name()) {
				continue
			}
			if !yield(fn) {
				break
			}
		}
	}
}

// FindFunc returns a function given its name or nil if not found.
func (pkg *Package) FindFunc(name string) PkgFunc {
	for _, fn := range pkg.Decls.Funcs {
		if fn.Name() == name {
			return fn
		}
	}
	return nil
}

// FindStatic returns a static variable given its name or nil if not found.
func (pkg *Package) FindStatic(name string) *VarExpr {
	for _, vars := range pkg.Decls.Vars {
		for _, vr := range vars.Exprs {
			if vr.VName.Name == name {
				return vr
			}
		}
	}
	return nil
}

// ExportedTypes returns the list of exported types of a package.
func (pkg *Package) ExportedTypes() []*NamedType {
	var types []*NamedType
	for _, tp := range pkg.Decls.Types {
		if !IsExported(tp.Name()) {
			continue
		}
		types = append(types, tp)
	}
	return types
}

// ExportedConsts returns the list of exported constants.
func (pkg *Package) ExportedConsts() []*ConstExpr {
	var exprs []*ConstExpr
	for _, csts := range pkg.Decls.Consts {
		for _, cst := range csts.Exprs {
			if !IsExported(cst.VName.Name) {
				continue
			}
			exprs = append(exprs, cst)
		}
	}
	return exprs
}

// ExportedStatics returns the list of exported static variables.
func (pkg *Package) ExportedStatics() []*VarExpr {
	var exprs []*VarExpr
	for _, vars := range pkg.Decls.Vars {
		for _, vr := range vars.Exprs {
			if !IsExported(vr.VName.Name) {
				continue
			}
			exprs = append(exprs, vr)
		}
	}
	return exprs
}

// DefineString return the path to the package.
func (pkg *Package) DefineString(*File) string {
	return pkg.Path()
}

func (*File) node() {}

// Name of the file.
func (f *File) Name() string {
	return f.Package.FSet.Position(f.Src.Pos()).Filename
}

// FileSet returns the package fileset.
func (f *File) FileSet() *token.FileSet {
	if f == nil {
		return nil
	}
	return f.Package.FSet
}

// Visit traverses the IR declarations, statements, types, and expressions in file.
func (f *File) Visit(finder Finder) {
	src := f.Src
	if src.Name != nil {
		finder.Consider(f.Package, src.Package, src.Name.End())
	}

	singleSpecDecls := make(map[ast.Spec]*ast.GenDecl)
	for _, decl := range src.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && !gen.Lparen.IsValid() && len(gen.Specs) == 1 {
			singleSpecDecls[gen.Specs[0]] = gen
		}
	}

	for _, imp := range f.Imports {
		start, end := specBounds(imp.Src, singleSpecDecls)
		finder.Consider(imp, start, end)
	}

	decls := f.Package.Decls
	if decls == nil {
		return
	}

	for _, cst := range decls.Consts {
		start, end := specBounds(cst.Src, singleSpecDecls)
		cst.visitSpec(finder, start, end)
	}

	for _, vr := range decls.Vars {
		start, end := specBounds(vr.Src, singleSpecDecls)
		vr.visitSpec(finder, start, end)
	}

	for _, typ := range decls.Types {
		start, end := specBounds(typ.Src, singleSpecDecls)
		typ.visitDecl(finder, start, end)
	}

	for _, fn := range decls.Funcs {
		fn.Visit(finder)
	}
}

func (*FuncDecl) node()         {}
func (*FuncDecl) storage()      {}
func (*FuncDecl) storageValue() {}
func (*FuncDecl) pkgFunc()      {}

// Unroll returns an error because function declarations do not support unrolling.
func (s *FuncDecl) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.Src, "%T does not support unrolling", s)
}

// Node returns the node in the AST tree.
func (s *FuncDecl) Node() ast.Node { return s.Src }

// Name of the function. Returns an empty string if the function is anonymous.
func (s *FuncDecl) Name() string {
	id := s.Src.Name
	if id == nil {
		return ""
	}
	return id.Name
}

// NameDef is the name definition of the function.
func (s *FuncDecl) NameDef() *ast.Ident {
	return s.Src.Name
}

// Value returns a reference to the function.
func (s *FuncDecl) Value(x Expr) Expr {
	return NewFuncValExpr(x, s)
}

// FullyQualifiedName returns a fully qualified function name, that is
// the full package path and the name of the function.
func (s *FuncDecl) FullyQualifiedName() string {
	return s.FFile.Package.Path() + "." + s.Name()
}

// Doc returns associated documentation or nil.
func (s *FuncDecl) Doc() *ast.CommentGroup {
	return s.Src.Doc
}

// Type returns the type of the function.
func (s *FuncDecl) Type() Type {
	return s.FType
}

// FuncType returns the concrete type of the function.
func (s *FuncDecl) FuncType() *FuncType {
	return s.FType
}

// Same returns true if the other storage is this storage.
func (s *FuncDecl) Same(o Storage) bool {
	return Storage(s) == o
}

// File declaring the function.
func (s *FuncDecl) File() *File {
	return s.FFile
}

// Annotations returns the annotations attached to the function.
func (s *FuncDecl) Annotations() *annotations.Annotations {
	return &s.Anns
}

// New returns a new function given a source, a file, and a type.
func (s *FuncDecl) New() PkgFunc {
	n := *s
	return &n
}

// ReferString returns the string representation of the node in an error message.
func (s *FuncDecl) ReferString(from *File) string {
	name := s.Name()
	if name == "" {
		return s.FuncType().ReferString(from)
	}
	if from != nil && s.FFile.Package != from.Package {
		return s.FFile.Package.Name.Name + "." + name
	}
	return name
}

// DefineString returns the GX source code of the node.
func (s *FuncDecl) DefineString(from *File) string {
	sig := s.FType.SourceSignature(from, s.Src.Name)
	if s.Body == nil {
		return sig
	}
	body := gxfmt.Indent(s.Body.SourceString(from))
	return fmt.Sprintf("%s {\n%s}", sig, body)
}

// Visit traverses the function declaration, its signature, and its body.
func (s *FuncDecl) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.FType.visitSignatureFields(f)
	if s.Body != nil {
		s.Body.Visit(f)
	}
}

func (*FuncBuiltin) node()         {}
func (*FuncBuiltin) storage()      {}
func (*FuncBuiltin) storageValue() {}
func (*FuncBuiltin) pkgFunc()      {}

// Unroll returns an error because builtin functions do not support unrolling.
func (s *FuncBuiltin) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.Src, "%T does not support unrolling", s)
}

// Node returns the node in the AST tree.
func (s *FuncBuiltin) Node() ast.Node { return s.Src }

// Name of the function. Returns an empty string if the function is anonymous.
func (s *FuncBuiltin) Name() string {
	return s.NameDef().Name
}

// NameDef is the name definition of the function.
func (s *FuncBuiltin) NameDef() *ast.Ident {
	return s.Src.Name
}

// DefineString returns the GX source code of the receiver.
func (s *FuncBuiltin) DefineString(from *File) string {
	return s.Name()
}

// ReferString returns the string representing the function in an error message.
func (s *FuncBuiltin) ReferString(from *File) string {
	return s.File().Package.Name.Name + "." + s.Name()
}

// Value returns a reference to the function.
func (s *FuncBuiltin) Value(x Expr) Expr {
	return NewFuncValExpr(x, s)
}

// Doc returns associated documentation or nil.
func (s *FuncBuiltin) Doc() *ast.CommentGroup {
	return nil
}

// Type returns the type of the function.
func (s *FuncBuiltin) Type() Type {
	return s.FType
}

// FuncType returns the concrete type of the function.
func (s *FuncBuiltin) FuncType() *FuncType {
	return s.FType
}

// Same returns true if the other storage is this storage.
func (s *FuncBuiltin) Same(o Storage) bool {
	return Storage(s) == o
}

// File declaring the function.
func (s *FuncBuiltin) File() *File {
	return s.FFile
}

// Annotations returns the annotations attached to the function.
func (s *FuncBuiltin) Annotations() *annotations.Annotations {
	return &s.Anns
}

// New returns a new function given a source, a file, and a type.
func (s *FuncBuiltin) New() PkgFunc {
	n := *s
	return &n
}

// Visit traverses the builtin function declaration and its signature.
func (s *FuncBuiltin) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.FType.visitSignatureFields(f)
}

func (*FuncKeyword) node()    {}
func (*FuncKeyword) storage() {}

// Unroll returns an error because keyword functions do not support unrolling.
func (s *FuncKeyword) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(s.ID, "%T does not support unrolling", s)
}

// Node returns the node in the AST tree.
func (s *FuncKeyword) Node() ast.Node { return s.ID }

// NameDef is the name definition of the function.
func (s *FuncKeyword) NameDef() *ast.Ident {
	return s.ID
}

// Name of the function. Returns an empty string if the function is anonymous.
func (s *FuncKeyword) Name() string {
	return s.ID.Name
}

// Doc returns associated documentation or nil.
func (s *FuncKeyword) Doc() *ast.CommentGroup {
	return nil
}

// Type returns the type of the function.
func (s *FuncKeyword) Type() Type {
	return keywordType()
}

// FuncType returns the concrete type of the function.
func (s *FuncKeyword) FuncType() *FuncType {
	return nil
}

// File declaring the function.
func (s *FuncKeyword) File() *File {
	return nil
}

// Annotations returns the annotations attached to the function.
func (s *FuncKeyword) Annotations() *annotations.Annotations {
	return nil
}

// Same returns true if the other storage is this storage.
func (s *FuncKeyword) Same(o Storage) bool {
	return Storage(s) == o
}

// DefineString return the name of the keyword.
func (s *FuncKeyword) DefineString(*File) string {
	return s.ID.Name
}

// ReferString returns the string representing the function in an error message.
func (s *FuncKeyword) ReferString(from *File) string {
	return s.DefineString(from)
}

// Visit considers the keyword function identifier.
func (s *FuncKeyword) Visit(f Finder) {
	considerPtr(f, s, s.ID)
}

func (*FuncLit) node()         {}
func (*FuncLit) storage()      {}
func (*FuncLit) storageValue() {}

// Name of the function. Returns an empty string since literals are always anonymous.
func (s *FuncLit) Name() string {
	return ""
}

// Store returns the function literal as a store.
func (s *FuncLit) Store() Storage {
	return s
}

// Unroll the expression.
func (s *FuncLit) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	body, ok := s.Body.UnrollBlock(ev, urlr)
	return &ast.FuncLit{
		Type: s.FType.Src,
		Body: body,
	}, ok
}

// NameDef returns nil because function literals are anonymous.
func (s *FuncLit) NameDef() *ast.Ident {
	return nil
}

// Value returns the function literal as an assignable expression.
func (s *FuncLit) Value(x Expr) Expr {
	return NewFuncValExpr(x, s)
}

// DefineString returns the name of the function.
func (s *FuncLit) DefineString(from *File) string {
	sig := s.FType.DefineString(from)
	body := gxfmt.Indent(s.Body.SourceString(from))
	return fmt.Sprintf("%s {\n%s}", sig, body)
}

// ReferString returns the string representation of the node in an error message.
func (s *FuncLit) ReferString(from *File) string {
	return s.FType.ReferString(from)
}

// SourceString returns the GX source code of the expression.
func (s *FuncLit) SourceString(from *File) string {
	return s.DefineString(from)
}

// Doc returns associated documentation or nil.
func (s *FuncLit) Doc() *ast.CommentGroup {
	return nil
}

// File declaring the function literal.
func (s *FuncLit) File() *File {
	return s.FFile
}

// Type returns the type of the function.
func (s *FuncLit) Type() Type {
	return s.FType
}

// FuncType returns the concrete type of the function.
func (s *FuncLit) FuncType() *FuncType {
	return s.FType
}

// Same returns true if the other storage is this storage.
func (s *FuncLit) Same(o Storage) bool {
	return Storage(s) == o
}

// Node returns the node in the AST tree.
func (s *FuncLit) Node() ast.Node { return s.Src }

// Expr returns the expression AST.
func (s *FuncLit) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the function literal.
func (s *FuncLit) Refer(*File) ast.Expr { return s.Src }

// Annotations returns the annotations attached to the function.
func (s *FuncLit) Annotations() *annotations.Annotations {
	return &s.Anns
}

// Visit traverses the function literal, its signature, and its body.
func (s *FuncLit) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.FType.visitSignatureFields(f)
	if s.Body != nil {
		s.Body.Visit(f)
	}
}

func (*ConstSpec) node() {}

// File declaring the constants.
func (s *ConstSpec) File() *File {
	return s.FFile
}

// Visit traverses the constant specification and its expressions.
func (s *ConstSpec) Visit(f Finder) {
	s.visitSpec(f, s.Src.Pos(), s.Src.End())
}

func (s *ConstSpec) visitSpec(f Finder, start, end token.Pos) {
	if !f.Consider(s, start, end) {
		return
	}
	s.Type.visitWithAST(f, s.Src.Type)
	for _, ce := range s.Exprs {
		ce.Visit(f)
	}
}

func (*ConstExpr) node()         {}
func (*ConstExpr) storage()      {}
func (*ConstExpr) storageValue() {}

// Unroll returns an error because constant expressions do not support unrolling.
func (cst *ConstExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(cst.VName, "%T does not support unrolling", cst)
}

// Node returns the node in the AST tree.
func (cst *ConstExpr) Node() ast.Node {
	return cst.VName
}

// Same returns true if the other storage is this storage.
func (cst *ConstExpr) Same(o Storage) bool {
	return Storage(cst) == o
}

// File defining the constant.
func (cst *ConstExpr) File() *File {
	return cst.Decl.FFile
}

// NameDef returns the name defining the storage.
func (cst *ConstExpr) NameDef() *ast.Ident {
	return cst.VName
}

// Type returns the type of an expression.
func (cst *ConstExpr) Type() Type {
	if cst.Val == nil {
		return UnknownType()
	}
	return cst.Val.Type()
}

// Value assigned to the constant.
func (cst *ConstExpr) Value(Expr) Expr {
	return cst.Val
}

// SourceString returns the GX source code of the expression.
func (cst *ConstExpr) SourceString() string {
	return fmt.Sprintf("const %s", cst.VName.Name)
}

// Visit traverses the constant identifier and its assigned expression.
func (cst *ConstExpr) Visit(f Finder) {
	considerPtr(f, cst, cst.VName)
	if cst.Val != nil {
		cst.Val.Visit(f)
	}
}

func (*VarSpec) node() {}

// File declaring the variables.
func (s *VarSpec) File() *File {
	return s.FFile
}

// Visit traverses the variable specification, its names, its declared type, and any multi-return initializer call.
func (s *VarSpec) Visit(f Finder) {
	s.visitSpec(f, s.Src.Pos(), s.Src.End())
}

func (s *VarSpec) visitSpec(f Finder, start, end token.Pos) {
	if !f.Consider(s, start, end) {
		return
	}
	for _, ve := range s.Exprs {
		ve.Visit(f)
	}
	visitTypeRef(f, s.TypeV, s.Src.Type)
	if s.Call != nil {
		s.Call.Visit(f)
	}
}

func (*VarExpr) node()    {}
func (*VarExpr) storage() {}

// Unroll returns an error because variable expressions do not support unrolling.
func (vr *VarExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(vr.VName, "%T does not support unrolling", vr)
}

// Node returns the node in the AST tree.
func (vr *VarExpr) Node() ast.Node {
	return vr.VName
}

// Same returns true if the other storage is this storage.
func (vr *VarExpr) Same(o Storage) bool {
	return Storage(vr) == o
}

// Type returns the type of an expression.
func (vr *VarExpr) Type() Type {
	if vr.Typ != nil {
		return vr.Typ
	}
	if vr.Decl != nil && vr.Decl.TypeV != nil {
		return vr.Decl.TypeV
	}
	return InvalidType()
}

// NameDef returns the identifier for the static variable.
func (vr *VarExpr) NameDef() *ast.Ident {
	return vr.VName
}

// Visit considers the variable identifier and any initializer expression.
func (vr *VarExpr) Visit(f Finder) {
	considerPtr(f, vr, vr.VName)
	if vr.Val != nil {
		vr.Val.Visit(f)
	}
}

// ----------------------------------------------------------------------------
// Fields in function arguments, results, and structures.
type (
	// FieldList is a list of fields, enclosed by parentheses,
	// curly braces, or square brackets.
	FieldList struct {
		Src    *ast.FieldList
		Parent SourceFile
		List   []*FieldGroup
	}

	// FieldGroup is a list of field matched to a type.
	FieldGroup struct {
		Src    *ast.Field
		Parent *FieldList
		Fields []*Field
		Type   *TypeValExpr
		Anns   annotations.Annotations
	}

	// Field is a field belonging to a field group.
	Field struct {
		Orig  *Field
		Group *FieldGroup

		Pos  int
		Name *ast.Ident
	}
)

var (
	_ Node = (*FieldList)(nil)
	_ Node = (*FieldGroup)(nil)
	_ Node = (*Field)(nil)
)

func (*FieldList) node() {}

// Node returns the source defining the field.
func (s *FieldList) Node() ast.Node {
	return s.Src
}

// Fields returns a list of all the fields in the structure
// in a consistent order which can be used as a reference.
func (s *FieldList) Fields() []*Field {
	if s == nil {
		return nil
	}
	var fields []*Field
	for _, grp := range s.List {
		if len(grp.Fields) == 0 {
			fields = append(fields, &Field{
				Group: grp,
			})
			continue
		}
		for _, field := range grp.Fields {
			fields = append(fields, field)
		}
	}
	return fields
}

// FindField returns the field matching the given name or nil if not found.
func (s *FieldList) FindField(name string) *Field {
	for _, grp := range s.List {
		for _, field := range grp.Fields {
			if field.Name.Name == name {
				return field
			}
		}
	}
	return nil
}

// Len returns the total number of fields in the list.
func (s *FieldList) Len() int {
	if s == nil {
		return 0
	}
	r := 0
	for _, grp := range s.List {
		r += grp.NumFields()
	}
	return r
}

// Type returns the fields as a type.
func (s *FieldList) Type() Type {
	switch s.Len() {
	case 0:
		return VoidType()
	case 1:
		return s.Fields()[0].Type()
	}
	return s.TupleType()
}

// TupleType returns the fields as a tuple, regardless of their number.
func (s *FieldList) TupleType() *TupleType {
	fields := s.Fields()
	types := make([]Type, len(fields))
	for i, field := range fields {
		types[i] = field.Type()
	}
	return &TupleType{
		Types: types,
	}
}

// Visit traverses the field list and its groups.
func (s *FieldList) Visit(f Finder) {
	if s == nil {
		return
	}
	considerPtr(f, s, s.Src)
	for _, grp := range s.List {
		grp.Visit(f)
	}
}

func (*FieldGroup) node() {}

// Node returns the node in the AST tree.
func (s *FieldGroup) Node() ast.Node {
	return s.Src
}

// NumFields returns the number of field in the group.
func (s *FieldGroup) NumFields() int {
	if len(s.Fields) == 0 {
		return 1
	}
	return len(s.Fields)
}

// Annotations returns the annotations attached to the field group.
func (s *FieldGroup) Annotations() *annotations.Annotations {
	return &s.Anns
}

// SourceString returns the GX source code to define the field group.
func (s *FieldGroup) SourceString(from *File) string {
	var fNames []string
	for _, field := range s.Fields {
		fNames = append(fNames, field.Name.Name)
	}
	typ := s.Type.SourceString(from)
	names := ""
	if len(fNames) > 0 {
		names = strings.Join(fNames, ", ") + " "
	}
	return names + typ
}

// Visit traverses the field group, its type, and its named fields.
func (s *FieldGroup) Visit(f Finder) {
	considerPtr(f, s, s.Src)
	var srcType ast.Expr
	if s.Src != nil {
		srcType = s.Src.Type
	}
	s.Type.visitWithAST(f, srcType)
	for _, field := range s.Fields {
		field.Visit(f)
	}
}

func (s *Field) node() {}

// Expr returns
func (s *Field) Expr() ast.Expr {
	return s.Name
}

// Node returns the source defining the field.
func (s *Field) Node() ast.Node {
	if s.Name == nil {
		return s.Group.Node()
	}
	return s.Name
}

// Storage returns a storage pointing to the field.
func (s *Field) Storage() *FieldStorage {
	return &FieldStorage{Field: s}
}

// Origin from which this field derived from.
func (s *Field) Origin() *Field {
	if s.Orig == nil {
		return s
	}
	return s.Orig
}

// Type returns the type of the field.
func (s *Field) Type() Type {
	return s.Group.Type.Val()
}

// Visit considers the field identifier.
func (s *Field) Visit(f Finder) {
	considerPtr(f, s, s.Name)
}

// ----------------------------------------------------------------------------
// Expressions.
type (
	// Expr is an expression that returns a (typed) result.
	Expr interface {
		Node
		StringSourcer
		// Unroll the expression.
		Unroll(Fetcher, Unroller) (ast.Expr, bool)
		// Expr returns the syntax tree of the expression.
		Expr() ast.Expr
		// Refer returns an AST expression referencing the expression from file.
		Refer(file *File) ast.Expr
		// Type of the expression.
		Type() Type
	}

	// ExprToStorage is an expression pointing to a storage.
	ExprToStorage interface {
		Expr
		WithStore
	}

	// StringLiteral is a string defined by a literal.
	StringLiteral struct {
		Src *ast.BasicLit
	}

	// Number is a constant defined in the source code to which no concrete type has been assigned.
	Number interface {
		Expr
		numberExpr()
	}

	// NumberFloat is a float number for which the type has not been inferred yet.
	NumberFloat struct {
		Src *ast.BasicLit
		Val *big.Float
	}

	// NumberInt is an integer number for which the type has not been inferred yet.
	NumberInt struct {
		Src *ast.BasicLit
		Val *big.Int
	}

	// NumberCastExpr casts a number to a given type.
	NumberCastExpr struct {
		X   Expr
		Typ Type
	}

	// ArrayLitExpr is an array literal.
	ArrayLitExpr struct {
		Src  *ast.CompositeLit
		Typ  ArrayType
		Elts []Expr
	}

	// FieldLit assigns a value to a field in a structure literal.
	FieldLit struct {
		*FieldStorage
		X Expr
	}

	// StructLitExpr is a structure literal.
	StructLitExpr struct {
		Src  *ast.CompositeLit
		Elts []*FieldLit
		Typ  Type
	}

	// UnaryExpr is an operator with a single argument.
	UnaryExpr struct {
		Src *ast.UnaryExpr
		X   Expr
	}

	// ParenExpr is a parenthesized expression.
	ParenExpr struct {
		Src *ast.ParenExpr
		X   Expr
	}

	// BinaryExpr is an operator with two arguments.
	BinaryExpr struct {
		Src  *ast.BinaryExpr
		X, Y Expr
		Typ  Type
	}

	// TypeValExpr is an expression pointing to a type.
	TypeValExpr struct {
		src ast.Expr
		val Type
	}

	// FuncValExpr is an expression pointing to a function.
	FuncValExpr struct {
		x Expr
		f Func
		// T is the function type if the function has been specialised by the call
		// (in the context of generic functions).
		t *FuncType
	}

	// Callee function being called from a call expression.
	Callee interface {
		Expr
		Specialise(Specialiser) (Callee, bool)
		Func() Func
		FuncType() *FuncType
	}

	// FuncCallExpr is an expression calling a function.
	FuncCallExpr struct {
		Src    *ast.CallExpr
		Args   []Expr
		Callee Callee
	}

	// CallResultExpr represents the ith result of a function call as an expression.
	CallResultExpr struct {
		Index int
		Call  *FuncCallExpr
	}

	// TypeCastExpr is an abstract type conversion.
	TypeCastExpr interface {
		Expr
		Orig() Expr
	}

	// CastExpr casts a type to another.
	CastExpr struct {
		Src ast.Expr
		Typ Type

		X Expr
	}

	// TypeAssertExpr casts a type to another while disabling compiler checks on array dimensions.
	// Dimension checks are postponed from compilation time to run time.
	TypeAssertExpr struct {
		Src *ast.TypeAssertExpr
		Typ Type

		X Expr
	}

	// Ident is a reference to a value.
	Ident struct {
		Src  *ast.Ident
		Stor Storage
	}

	// PackageRef is a reference to a package.
	PackageRef struct {
		X    *Ident
		Decl *ImportDecl
	}

	// SelectorExpr selects a field on a structure.
	SelectorExpr struct {
		Src  *ast.SelectorExpr
		X    Expr
		Stor Storage
	}

	// SpecTypeExpr is an expression specializing a type.
	SpecTypeExpr struct {
		Src   *ast.IndexExpr
		X     Expr
		Index Expr
		Typ   Type
	}

	// IndexExpr selects an index on a indexable type.
	IndexExpr struct {
		Src   *ast.IndexExpr
		X     Expr
		Index Expr
		Typ   Type
	}

	// IndexListExpr selects an index on a indexable type.
	IndexListExpr struct {
		Src     *ast.IndexListExpr
		X       Expr
		Indices Expr
		Typ     Type
	}

	// EinsumExpr represents an einsum expression.
	EinsumExpr struct {
		Src        ast.Expr
		X, Y       Expr
		BatchAxes  [2][]int
		ReduceAxes [2][]int
		Typ        Type
	}

	// RuntimeValue is a value that only exists at runtime, that is
	// when GX code is being interpreted.
	RuntimeValue interface {
		Type() Type
	}

	// Tuple is a group of expression.
	Tuple struct {
		Exprs []Expr
	}
)

var (
	_ Number             = (*NumberFloat)(nil)
	_ Number             = (*NumberInt)(nil)
	_ Expr               = (*NumberCastExpr)(nil)
	_ Expr               = (*StringLiteral)(nil)
	_ Expr               = (*ArrayLitExpr)(nil)
	_ Expr               = (*StructLitExpr)(nil)
	_ StorageWithValue   = (*FieldLit)(nil)
	_ Expr               = (*UnaryExpr)(nil)
	_ Expr               = (*ParenExpr)(nil)
	_ WithStore          = (*ParenExpr)(nil)
	_ ExprWithSpecialise = (*ParenExpr)(nil)
	_ ExprWithSpecialise = (*BinaryExpr)(nil)
	_ CallExpr           = (*FuncCallExpr)(nil)
	_ ExprWithSpecialise = (*FuncCallExpr)(nil)
	_ Expr               = (*CallResultExpr)(nil)
	_ TypeCastExpr       = (*CastExpr)(nil)
	_ TypeCastExpr       = (*TypeAssertExpr)(nil)
	_ ExprWithSpecialise = (*Ident)(nil)
	_ ExprWithUnify      = (*Ident)(nil)
	_ WithStore          = (*Ident)(nil)
	_ Expr               = (*PackageRef)(nil)
	_ Expr               = (*SelectorExpr)(nil)
	_ WithStore          = (*SelectorExpr)(nil)
	_ ExprWithSpecialise = (*IndexExpr)(nil)
	_ Expr               = (*SpecTypeExpr)(nil)
	_ Expr               = (*IndexListExpr)(nil)
	_ Expr               = (*EinsumExpr)(nil)
	_ Node               = (*Tuple)(nil)

	_ Expr      = (*FuncValExpr)(nil)
	_ Callee    = (*FuncValExpr)(nil)
	_ Expr      = (*TypeValExpr)(nil) // Use Expr to store a type in a field (in function type params).
	_ WithStore = (*TypeValExpr)(nil)
)

func (s *NumberFloat) node()       {}
func (s *NumberFloat) numberExpr() {}

// Expr returns the expression AST.
func (s *NumberFloat) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the float literal.
func (s *NumberFloat) Refer(*File) ast.Expr {
	if s.Src != nil && s.Src.Value != "" {
		return s.Src
	}
	return &ast.BasicLit{
		Kind:  token.FLOAT,
		Value: s.Val.String(),
	}
}

// Unroll the expression.
func (s *NumberFloat) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Expr(), true
}

// Zero returns a zero float number.
func (s *NumberFloat) Zero() Expr {
	return zeroFloat
}

// Node returns the node in the AST tree.
func (s *NumberFloat) Node() ast.Node { return s.Src }

// Type returns the type returned by the function call.
func (s *NumberFloat) Type() Type { return NumberFloatType() }

// DefaultType returns the default type of the number.
func (s NumberFloat) DefaultType() Type { return TypeFromKind(irkind.Float64) }

// SourceString returns the GX source code of the expression.
func (s *NumberFloat) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit considers the floating-point literal.
func (s *NumberFloat) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (s *NumberInt) node()       {}
func (s *NumberInt) numberExpr() {}

// Expr returns the expression AST.
func (s *NumberInt) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the integer literal.
func (s *NumberInt) Refer(*File) ast.Expr {
	if s.Src != nil && s.Src.Value != "" {
		return s.Src
	}
	return &ast.BasicLit{
		Kind:  token.INT,
		Value: s.Val.String(),
	}
}

// Zero returns a zero float number.
func (s *NumberInt) Zero() Expr {
	return zero
}

// Unroll the expression.
func (s *NumberInt) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Expr(), true
}

// Node returns the node in the AST tree.
func (s *NumberInt) Node() ast.Node { return s.Src }

// Type returns the type returned by the function call.
func (s *NumberInt) Type() Type { return NumberIntType() }

// DefaultType returns the default type of the number.
func (s NumberInt) DefaultType() Type { return TypeFromKind(irkind.Int) }

// SourceString returns the GX source code of the expression.
func (s *NumberInt) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit considers the integer literal.
func (s *NumberInt) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (s *NumberCastExpr) node() {}

// Node returns the node in the AST tree.
func (s *NumberCastExpr) Node() ast.Node { return s.X.Node() }

// Expr returns the expression AST.
func (s *NumberCastExpr) Expr() ast.Expr { return s.X.Expr() }

// Refer returns an AST expression referencing the cast number from file.
func (s *NumberCastExpr) Refer(file *File) ast.Expr { return s.X.Refer(file) }

// Unroll the expression.
func (s *NumberCastExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Expr(), true
}

// Type returns the type returned by the function call.
func (s *NumberCastExpr) Type() Type { return s.Typ }

// SourceString representation of the number.
func (s *NumberCastExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Specialise a type to a given target.
func (s *NumberCastExpr) Specialise(spec Specialiser) (Expr, bool) {
	x := *s
	var ok bool
	x.X, ok = specialiseExpr(spec, x.X)
	return &x, ok
}

// Visit traverses the underlying expression of a number cast.
func (s *NumberCastExpr) Visit(f Finder) {
	s.X.Visit(f)
}

func (s *StringLiteral) node() {}

// Expr returns the AST expression.
func (s *StringLiteral) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the string literal.
func (s *StringLiteral) Refer(*File) ast.Expr { return s.Src }

// Unroll the expression.
func (s *StringLiteral) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Expr(), true
}

// Node returns the node in the AST tree.
func (s *StringLiteral) Node() ast.Node { return s.Src }

// Type returns the type returned by the function call.
func (s *StringLiteral) Type() Type { return StringType() }

// SourceString returns the GX source code of the string literal.
func (s *StringLiteral) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit considers the string literal.
func (s *StringLiteral) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (s *ArrayLitExpr) node() {}

// Node returns the node in the AST tree.
func (s *ArrayLitExpr) Node() ast.Node {
	return s.Src
}

// Type returns the type returned by the function call.
func (s *ArrayLitExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *ArrayLitExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the array literal from file.
func (s *ArrayLitExpr) Refer(file *File) ast.Expr {
	elts := make([]ast.Expr, len(s.Elts))
	for i, elt := range s.Elts {
		elts[i] = elt.Refer(file)
	}
	return &ast.CompositeLit{
		Type: s.Typ.Refer(file),
		Elts: elts,
	}
}

// Unroll the expression.
func (s *ArrayLitExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	elts := make([]ast.Expr, len(s.Elts))
	ok := true
	for i, elt := range s.Elts {
		var eltOk bool
		elts[i], eltOk = elt.Unroll(ev, urlr)
		ok = ok && eltOk
	}
	return &ast.CompositeLit{
		Type: s.Typ.Refer(ev.File()),
		Elts: elts,
	}, ok
}

// Values returns the expressions defining the values of the array.
func (s *ArrayLitExpr) Values() []Expr { return s.Elts }

// SourceString returns the GX source code of the node.
func (s *ArrayLitExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the array literal expression, its type, and its elements.
func (s *ArrayLitExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	visitTypeRef(f, s.Typ, s.Src.Type)
	for _, elt := range s.Elts {
		elt.Visit(f)
	}
}

func (s *StructLitExpr) node() {}

// Node returns the node in the AST tree.
func (s *StructLitExpr) Node() ast.Node { return s.Src }

// Type returns the type returned by the function call.
func (s *StructLitExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *StructLitExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the struct literal from file.
func (s *StructLitExpr) Refer(file *File) ast.Expr {
	elts := make([]ast.Expr, 0, len(s.Elts))
	for _, elt := range s.Elts {
		if elt.X == nil {
			continue
		}
		elts = append(elts, &ast.KeyValueExpr{
			Key:   elt.NameDef(),
			Value: elt.X.Refer(file),
		})
	}
	return &ast.CompositeLit{
		Type: s.Typ.Refer(file),
		Elts: elts,
	}
}

// Unroll the expression.
func (s *StructLitExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	elts := make([]ast.Expr, len(s.Elts))
	ok := true
	for i, elt := range s.Elts {
		var eltOk bool
		elts[i], eltOk = elt.Unroll(ev, urlr)
		ok = ok && eltOk
	}
	return &ast.CompositeLit{
		Type: s.Typ.Refer(ev.File()),
		Elts: elts,
	}, ok
}

// SourceString returns the GX source code of the node.
func (s *StructLitExpr) SourceString(from *File) string {
	if len(s.Elts) == 0 {
		return fmt.Sprintf("%s{}", s.Type().ReferString(from))
	}
	elts := make([]string, len(s.Elts))
	for i, elt := range s.Elts {
		fieldName := elt.Field.Name.Name
		fieldValue := elt.X.SourceString(from)
		fieldValue = gxfmt.IndentSkip(1, fieldValue)
		elts[i] = fmt.Sprintf("\t%s: %s,", fieldName, fieldValue)
	}
	return fmt.Sprintf("%s{\n%s\n}", s.Type().ReferString(from), strings.Join(elts, "\n"))
}

// Visit traverses the struct literal expression, its type, and its keyed fields.
func (s *StructLitExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	visitTypeRef(f, s.Typ, s.Src.Type)
	byName := make(map[string]*FieldLit, len(s.Elts))
	for _, fl := range s.Elts {
		byName[fl.Field.Name.Name] = fl
	}
	for _, astElt := range s.Src.Elts {
		kv := astElt.(*ast.KeyValueExpr)
		byName[kv.Key.(*ast.Ident).Name].visitWithAST(f, kv)
	}
}

func (s *UnaryExpr) node() {}

// Node returns the node in the AST tree.
func (s *UnaryExpr) Node() ast.Node { return s.Src }

// Type returns the type returned by the expression.
func (s *UnaryExpr) Type() Type { return s.X.Type() }

// Unroll the expression.
func (s *UnaryExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, ok := s.X.Unroll(ev, urlr)
	return &ast.UnaryExpr{Op: s.Src.Op, X: x}, ok
}

// Expr returns the expression in the source code.
func (s *UnaryExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the unary expression from file.
func (s *UnaryExpr) Refer(file *File) ast.Expr {
	return &ast.UnaryExpr{
		Op: s.Src.Op,
		X:  s.X.Refer(file),
	}
}

// SourceString returns the GX source code of the expression.
func (s *UnaryExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the unary expression and its operand.
func (s *UnaryExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
}

func (s *ParenExpr) node() {}

// Node returns the node in the AST tree.
func (s *ParenExpr) Node() ast.Node { return s.Src }

// Type returns the type returned by the expression.
func (s *ParenExpr) Type() Type { return s.X.Type() }

// Expr returns the expression in the source code.
func (s *ParenExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the parenthesized expression from file.
func (s *ParenExpr) Refer(file *File) ast.Expr {
	return &ast.ParenExpr{
		X: s.X.Refer(file),
	}
}

// Unroll the expression.
func (s *ParenExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, ok := s.X.Unroll(ev, urlr)
	return &ast.ParenExpr{X: x}, ok
}

// Store returns the storage referenced by this expression.
func (s *ParenExpr) Store() Storage {
	withStore, ok := s.X.(WithStore)
	if !ok {
		return nil
	}
	return withStore.Store()
}

// Specialise the expression.
func (s *ParenExpr) Specialise(spec Specialiser) (Expr, bool) {
	r := *s
	var ok bool
	r.X, ok = specialiseExpr(spec, s.X)
	return &r, ok
}

// SourceString returns the GX source code of the node.
func (s *ParenExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the parenthesized expression and its inner expression.
func (s *ParenExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
}

func (s *BinaryExpr) node() {}

// Node returns the node in the AST tree.
func (s *BinaryExpr) Node() ast.Node { return s.Src }

// Type returned by the expression.
func (s *BinaryExpr) Type() Type { return s.Typ }

// Expr returns the expression in the source code.
func (s *BinaryExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the binary expression from file.
func (s *BinaryExpr) Refer(file *File) ast.Expr {
	return &ast.BinaryExpr{
		Op: s.Src.Op,
		X:  s.X.Refer(file),
		Y:  s.Y.Refer(file),
	}
}

// Unroll the expression.
func (s *BinaryExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, xOk := s.X.Unroll(ev, urlr)
	y, yOk := s.Y.Unroll(ev, urlr)
	return &ast.BinaryExpr{Op: s.Src.Op, X: x, Y: y}, xOk && yOk
}

// Specialise an expression.
func (s *BinaryExpr) Specialise(spec Specialiser) (Expr, bool) {
	x := *s
	var xOk, yOk bool
	x.X, xOk = specialiseExpr(spec, s.X)
	x.Y, yOk = specialiseExpr(spec, s.Y)
	return &x, xOk && yOk
}

// SourceString returns the GX source code of the node.
func (s *BinaryExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the binary expression and its operands.
func (s *BinaryExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	s.Y.Visit(f)
}

// TypeExpr builds an expression given a type.
func TypeExpr(src ast.Expr, t Type) *TypeValExpr {
	if src == nil {
		src = t.Refer(nil)
	}
	return &TypeValExpr{src: src, val: t}
}

func (s *TypeValExpr) node() {}

// Node returns the node in the AST tree.
func (s *TypeValExpr) Node() ast.Node { return s.Expr() }

// Expr returns the AST expression.
func (s *TypeValExpr) Expr() ast.Expr { return s.src }

// Refer returns an AST expression referencing the type from file.
func (s *TypeValExpr) Refer(file *File) ast.Expr { return s.val.Refer(file) }

// Unroll the expression.
func (s *TypeValExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.val.Refer(ev.File()), true
}

// Type of the function being called.
func (s *TypeValExpr) Type() Type {
	// The value of the reference is stored in the Typ field.
	// The type of that value is a meta-type.
	return MetaType()
}

// Specialise the type of the expression.
func (s *TypeValExpr) Specialise(spec Specialiser) (*TypeValExpr, bool) {
	tpExpr := *s
	var ok bool
	tpExpr.val, ok = tpExpr.val.Specialise(spec)
	return &tpExpr, ok
}

// Instantiate the type of the expression.
func (s *TypeValExpr) Instantiate(ev Fetcher, spec Instantiator) (*TypeValExpr, bool) {
	tpExpr := *s
	var ok bool
	tpExpr.val, ok = tpExpr.val.Instantiate(ev, spec)
	return &tpExpr, ok
}

// IndexForVarArgs returns a type expression specific to a given index in varargs.
func (s *TypeValExpr) IndexForVarArgs(errsrc ErrSource, i int) (Expr, bool) {
	tpExpr := *s
	var ok bool
	tpExpr.val, ok = tpExpr.val.IndexForVarArgs(errsrc, i)
	return &tpExpr, ok
}

// Val returns the type referenced by the expression.
func (s *TypeValExpr) Val() Type {
	return s.val
}

// Store storing the type.
func (s *TypeValExpr) Store() Storage { return s.val }

// SourceString represents the field list as GX source code.
func (s *TypeValExpr) SourceString(from *File) string {
	return s.val.ReferString(from)
}

// Visit traverses the type-value expression and its referenced type.
func (s *TypeValExpr) Visit(f Finder) {
	s.visitWithAST(f, nil)
}

func (s *TypeValExpr) visitWithAST(f Finder, outerAST ast.Expr) {
	if s == nil {
		return
	}
	src := outerAST
	if src == nil {
		src = s.Expr()
	}
	if !considerNode(f, s, src) {
		return
	}
	s.Val().Visit(f)
}

// NewFuncValExpr returns a new expression referencing a function.
func NewFuncValExpr(x Expr, fn Func) *FuncValExpr {
	return &FuncValExpr{x: x, f: fn, t: fn.FuncType()}
}

func (s *FuncValExpr) node() {}

// X returns the expression referencing the function.
func (s *FuncValExpr) X() Expr {
	return s.x
}

// Node returns the node in the AST tree.
func (s *FuncValExpr) Node() ast.Node { return s.Expr() }

// Expr returns the AST expression.
func (s *FuncValExpr) Expr() ast.Expr { return s.x.Expr() }

// Refer returns an AST expression referencing the function value from file.
func (s *FuncValExpr) Refer(file *File) ast.Expr { return s.x.Refer(file) }

// Func returns the function being called.
func (s *FuncValExpr) Func() Func {
	return s.f
}

// FuncType returns type of the function being.
// If the function is generic, the type is specialised.
func (s *FuncValExpr) FuncType() *FuncType {
	return s.t
}

// NewFType returns the expression for a new function type (e.g. after the function has been specialised).
func (s *FuncValExpr) NewFType(t *FuncType) *FuncValExpr {
	return &FuncValExpr{x: s.x, f: s.f, t: t}
}

// Specialise an expression.
func (s *FuncValExpr) Specialise(spec Specialiser) (Callee, bool) {
	r := *s
	var ok bool
	r.x, ok = specialiseExpr(spec, r.x)
	return &r, ok
}

// Type of the function being called.
func (s *FuncValExpr) Type() Type {
	return s.t
}

// Unroll the expression.
func (s *FuncValExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.x.Unroll(ev, urlr)
}

// SourceString representation.
func (s *FuncValExpr) SourceString(from *File) string {
	return s.x.SourceString(from)
}

// ReferString representation.
func (s *FuncValExpr) ReferString(from *File) string {
	callee := s.x.SourceString(from)
	fType := s.t
	if fType == nil {
		return callee
	}
	return fmt.Sprintf("%s(%s)", callee, fType.Params.ReferString(from))
}

// Visit traverses the expression referencing the function value.
func (s *FuncValExpr) Visit(f Finder) {
	s.x.Visit(f)
}

func (s *FuncCallExpr) node() {}

// Node returns the node in the AST tree.
func (s *FuncCallExpr) Node() ast.Node { return s.Call() }

// Call returns the source of the call.
func (s *FuncCallExpr) Call() *ast.CallExpr { return s.Src }

// Unroll the expression.
func (s *FuncCallExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	fun, ok := s.Callee.Unroll(ev, urlr)
	args := make([]ast.Expr, len(s.Args))
	for i, arg := range s.Args {
		var argOk bool
		args[i], argOk = arg.Unroll(ev, urlr)
		ok = ok && argOk
	}
	return &ast.CallExpr{
		Fun:  fun,
		Args: args,
	}, ok
}

// Type returns the type returned by the function call.
// Use CallExpr.Func.Type to get the type of the function being called.
func (s *FuncCallExpr) Type() Type {
	if s.Callee == nil {
		return InvalidType()
	}
	ftype := s.Callee.FuncType()
	if ftype.Nature.Unknown {
		return UnknownType()
	}
	return ftype.Results.Type()
}

// FuncCall returns the function call from the call.
func (s *FuncCallExpr) FuncCall() *FuncCallExpr {
	return s
}

// Expr returns the expression in the source code.
func (s *FuncCallExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the function call from file.
func (s *FuncCallExpr) Refer(file *File) ast.Expr {
	args := make([]ast.Expr, len(s.Args))
	for i, arg := range s.Args {
		args[i] = arg.Refer(file)
	}
	return &ast.CallExpr{
		Fun:  s.Callee.Refer(file),
		Args: args,
	}
}

// ExprFromResult returns an expression pointing to the ith result of a function call.
func (s *FuncCallExpr) ExprFromResult(i int) *CallResultExpr {
	return &CallResultExpr{
		Index: i,
		Call:  s,
	}
}

// Specialise the expression.
func (s *FuncCallExpr) Specialise(spec Specialiser) (Expr, bool) {
	r := *s
	argsOk := true
	// Allocate a new slice: r.Args shares its backing array with s.Args
	// and the original expression must not be modified.
	r.Args = make([]Expr, len(s.Args))
	for i, arg := range s.Args {
		var argOk bool
		r.Args[i], argOk = specialiseExpr(spec, arg)
		argsOk = argsOk && argOk
	}
	var calleeOk bool
	r.Callee, calleeOk = r.Callee.Specialise(spec)
	return &r, calleeOk && argsOk
}

// SourceString returns the GX source code of the node.
func (s *FuncCallExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the function call expression, its callee, and its arguments.
func (s *FuncCallExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.Callee.Visit(f)
	for i, arg := range s.Args {
		if i == len(s.Args)-1 && s.Src.Ellipsis.IsValid() {
			if unpack, ok := arg.(*UnpackExpr); ok {
				if !f.Consider(unpack, unpack.X.Node().Pos(), s.Src.Ellipsis+3) {
					continue
				}
			}
		}
		arg.Visit(f)
	}
}

func (s *CallResultExpr) node() {}

// Node returns the node in the AST tree.
func (s *CallResultExpr) Node() ast.Node { return s.Call.Node() }

// Type returns the type returned by the function call.
// Use CallExpr.Func.Type to get the type of the function being called.
func (s *CallResultExpr) Type() Type {
	return s.Call.Callee.FuncType().Results.Fields()[s.Index].Type()
}

// Expr returns the expression in the source code.
func (s *CallResultExpr) Expr() ast.Expr { return s.Call.Expr() }

// Refer returns an AST expression referencing the call result from file.
func (s *CallResultExpr) Refer(file *File) ast.Expr { return s.Call.Refer(file) }

// Unroll the expression.
func (s *CallResultExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Call.Unroll(ev, urlr)
}

// SourceString returns the GX source code of the node.
func (s *CallResultExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the underlying function call of a call-result expression.
func (s *CallResultExpr) Visit(f Finder) {
	s.Call.Visit(f)
}

func (s *CastExpr) node() {}

// Node returns the node in the AST tree.
func (s *CastExpr) Node() ast.Node { return s.Src }

// Type returns the target type of the cast.
func (s *CastExpr) Type() Type { return s.Typ }

// Expr returns the expression in the source code.
func (s *CastExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the cast expression from file.
func (s *CastExpr) Refer(file *File) ast.Expr {
	return &ast.CallExpr{
		Fun:  s.Typ.Refer(file),
		Args: []ast.Expr{s.X.Refer(file)},
	}
}

// Unroll the expression.
func (s *CastExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, xOk := s.X.Unroll(ev, urlr)
	return &ast.CallExpr{
		Fun:  s.Typ.Refer(ev.File()),
		Args: []ast.Expr{x},
	}, xOk
}

// Orig returns the expression being casted.
func (s *CastExpr) Orig() Expr { return s.X }

// SourceString returns the GX source code of the node.
func (s *CastExpr) SourceString(from *File) string {
	switch s.Typ.(type) {
	case *NamedType:
		return fmt.Sprintf("%s(%s)", s.Typ.ReferString(from), s.X.SourceString(from))
	case ArrayType:
		return fmt.Sprintf("%s(%s)", s.Typ.ReferString(from), s.X.SourceString(from))
	default:
		return fmt.Sprintf("(%s)(%s)", s.Typ.ReferString(from), s.X.SourceString(from))
	}
}

// Visit traverses the type cast expression, its target type, and its operand.
func (s *CastExpr) Visit(f Finder) {
	if call, ok := s.Src.(*ast.CallExpr); ok && call.Lparen.IsValid() {
		if !considerPtr(f, s, call) {
			return
		}
		visitTypeRef(f, s.Typ, call.Fun)
	}
	s.X.Visit(f)
}

func (s *TypeAssertExpr) node() {}

// Node returns the node in the AST tree.
func (s *TypeAssertExpr) Node() ast.Node { return s.Src }

// Type returns the target type of the cast.
func (s *TypeAssertExpr) Type() Type { return s.Typ }

// Expr returns the expression in the source code.
func (s *TypeAssertExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the type assertion from file.
func (s *TypeAssertExpr) Refer(file *File) ast.Expr {
	return &ast.TypeAssertExpr{
		Type: s.Typ.Refer(file),
		X:    s.X.Refer(file),
	}
}

// Unroll the expression.
func (s *TypeAssertExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, xOk := s.X.Unroll(ev, urlr)
	return &ast.TypeAssertExpr{
		Type: s.Typ.Refer(ev.File()),
		X:    x,
	}, xOk
}

// Orig returns the expression being casted.
func (s *TypeAssertExpr) Orig() Expr { return s.X }

// SourceString returns the GX source code of the node.
func (s *TypeAssertExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the type assertion expression, its operand, and its target type.
func (s *TypeAssertExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	visitTypeRef(f, s.Typ, s.Src.Type)
}

func (s *Ident) node() {}

// NewIdent returns a new ident pointing to a given storage.
func NewIdent(s Storage) *Ident {
	return &Ident{
		Src:  s.NameDef(),
		Stor: s,
	}
}

// Node returns the node in the AST tree.
func (s *Ident) Node() ast.Node { return s.Src }

// Unroll the expression.
func (s *Ident) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return urlr.SubstituteIdent(ev, s)
}

func (s *Ident) specialiseNonGeneric(spec Specialiser) (Expr, bool) {
	stor, ok := s.Stor.(StorageWithFile)
	if !ok {
		return s, true
	}
	storFile := stor.File()
	if storFile == nil {
		return s, true
	}
	from, x := spec.From()
	if from == storFile || (from != nil && from.Package == storFile.Package) {
		return s, true
	}
	return &SelectorExpr{
		Src: &ast.SelectorExpr{
			X:   x.Expr(),
			Sel: stor.NameDef(),
		},
		X: &ImportEmbedded{
			Src:     x.Expr(),
			Package: storFile.Package,
		},
		Stor: stor,
	}, true
}

// Specialise the identifier.
func (s *Ident) Specialise(spec Specialiser) (Expr, bool) {
	nonTypeParam, isGeneric := s.Stor.(*GenericNonTypeParam)
	if !isGeneric {
		return s.specialiseNonGeneric(spec)
	}
	val := spec.NonTypeFor(nonTypeParam)
	if val == nil {
		return s, true
	}
	return val.Value(), true
}

// Type returns the type returned by the function call.
// Use CallExpr.Func.Type to get the type of the function being called.
func (s *Ident) Type() Type { return s.Stor.Type() }

// Expr returns the expression in the source code.
func (s *Ident) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the identifier from file.
func (s *Ident) Refer(file *File) ast.Expr {
	name := s.Src
	if name == nil {
		name = s.Stor.NameDef()
	}
	switch stor := s.Stor.(type) {
	case StorageWithFile:
		return referInFile(file, stor.File(), name)
	case *ImportDecl:
		return referPackage(file, stor.Package, name)
	}
	return name
}

// Store returns the storage referenced by this expression.
func (s *Ident) Store() Storage { return s.Stor }

// SourceString returns the GX source code of the expression.
func (s *Ident) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

func (s *Ident) defineSingleAxis(uni Unifier, targets []AxisLengths, genericAxis *GenericNonTypeParam) ([]AxisLengths, bool) {
	if len(targets) == 0 {
		return nil, uni.Err().Appendf(uni.Source(), "no axis left to define generic parameter %s", genericAxis.NameDef().Name)
	}
	return targets[1:], uni.DefineNonType(genericAxis, targets[0].AsExpr())
}

func (s *Ident) defineShape(uni Unifier, targets []AxisLengths, genericAxis *GenericNonTypeParam) ([]AxisLengths, bool) {
	sliceExpr := &SliceLitExpr{
		Src:  &ast.ArrayType{},
		Typ:  IntSliceType(),
		Elts: make([]Expr, len(targets)),
	}
	for i, axlen := range targets {
		sliceExpr.Elts[i] = axlen.AsExpr()
	}
	return nil, uni.DefineNonType(genericAxis, sliceExpr)
}

// UnifyWith an expression with a generic non parameter.
func (s *Ident) UnifyWith(uni Unifier, targets []AxisLengths) ([]AxisLengths, bool) {
	genericAxis, isGenericAxis := s.Stor.(*GenericNonTypeParam)
	if !isGenericAxis || !uni.HasParam(genericAxis) {
		if s.Type().Kind() != irkind.Slice {
			return consumeAxis(targets), true
		}
		return nil, true
	}
	if genericAxis.Type().Kind() != irkind.Slice {
		return s.defineSingleAxis(uni, targets, genericAxis)
	}
	return s.defineShape(uni, targets, genericAxis)
}

// Visit considers the identifier expression.
func (s *Ident) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (s *PackageRef) node() {}

// Node returns the node in the AST tree.
func (s *PackageRef) Node() ast.Node { return s.Expr() }

// Expr returns the AST expression.
func (s *PackageRef) Expr() ast.Expr { return s.X.Expr() }

// Refer returns an AST expression referencing the package from file.
func (s *PackageRef) Refer(file *File) ast.Expr {
	if s.Decl == nil {
		return s.X.Src
	}
	return referPackage(file, s.Decl.Package, s.X.Src)
}

// Unroll the expression.
func (s *PackageRef) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.X.Src, true
}

// Type returns the package type.
func (s *PackageRef) Type() Type { return PackageType() }

// SourceString returns the GX source code of the expression.
func (s *PackageRef) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the identifier referencing the imported package.
func (s *PackageRef) Visit(f Finder) {
	s.X.Visit(f)
}

func (*FieldLit) node()         {}
func (*FieldLit) storageValue() {}

// Value returns the value stored in the field.
func (lit *FieldLit) Value(Expr) Expr {
	return lit.X
}

// Same returns true if the other storage is this storage.
func (lit *FieldLit) Same(o Storage) bool {
	return Storage(lit) == o
}

// Unroll the expression.
func (lit *FieldLit) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, ok := lit.X.Unroll(ev, urlr)
	return &ast.KeyValueExpr{
		Key:   lit.NameDef(),
		Value: x,
	}, ok
}

// Visit traverses the struct literal field and its assigned value.
func (lit *FieldLit) Visit(f Finder) {
	lit.visitWithAST(f, lit.Node())
}

func (lit *FieldLit) visitWithAST(f Finder, src ast.Node) {
	if !considerNode(f, lit, src) {
		return
	}
	if lit.X != nil {
		lit.X.Visit(f)
	}
}

func (s *SelectorExpr) node() {}

// Node returns the node in the AST tree.
func (s *SelectorExpr) Node() ast.Node { return s.Src }

// Unroll the expression.
func (s *SelectorExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, ok := s.X.Unroll(ev, urlr)
	return &ast.SelectorExpr{
		X:   x,
		Sel: s.Src.Sel,
	}, ok
}

// Type returns the type returned after the selection.
func (s *SelectorExpr) Type() Type { return s.Stor.Type() }

// Expr returns the AST expression.
func (s *SelectorExpr) Expr() ast.Expr { return s.Src }

func referredPackage(x Expr) *Package {
	switch x := x.(type) {
	case *ImportEmbedded:
		return x.Package
	case *PackageRef:
		if x.Decl != nil {
			return x.Decl.Package
		}
	case *Ident:
		if imp, ok := x.Stor.(*ImportDecl); ok {
			return imp.Package
		}
	}
	return nil
}

// Refer returns an AST expression referencing the selector expression from file.
func (s *SelectorExpr) Refer(file *File) ast.Expr {
	var sel *ast.Ident
	if s.Src != nil {
		sel = s.Src.Sel
	} else {
		sel = s.Stor.NameDef()
	}
	if pkg := referredPackage(s.X); file != nil && pkg != nil && pkg == file.Package {
		return sel
	}
	return &ast.SelectorExpr{
		X:   s.X.Refer(file),
		Sel: sel,
	}
}

// Select finds a method on a named type or a field in a structure.
func (s *SelectorExpr) Select(typ Type) (method PkgFunc, field *Field) {
	withMethods, ok := typ.(TypeMethods)
	if ok {
		method = MethodByName(withMethods, s.Src.Sel.Name)
	}
	if method != nil {
		return
	}
	under := Underlying(typ)
	strct, ok := under.(*StructType)
	if ok {
		field = strct.Fields.FindField(s.Src.Sel.Name)
		return
	}
	return
}

// Specialise the expression.
func (s *SelectorExpr) Specialise(spec Specialiser) (Expr, bool) {
	ident, isIdent := s.X.(*Ident)
	if !isIdent {
		return s, true
	}
	switch stor := ident.Stor.(type) {
	case *ImportDecl:
		return s.specialiseImport(spec, ident, stor), true
	case *GenericNonTypeParam:
		return s.specialiseNonTypeParam(spec, stor)
	}
	return s, true
}

// specialiseImport replaces the identifier referencing an imported package by the package itself.
// The expression can then be evaluated from a file that does not import the package
// (e.g. when a function signature is instantiated in the context of the caller).
func (s *SelectorExpr) specialiseImport(spec Specialiser, ident *Ident, decl *ImportDecl) Expr {
	if decl.Package == nil {
		return s
	}
	from, _ := spec.From()
	if from != nil && from.FindImport(decl.Path) == decl {
		// The expression is specialised for the file importing the package.
		return s
	}
	r := *s
	r.X = &ImportEmbedded{
		Src:     ident.Src,
		Package: decl.Package,
	}
	return &r
}

func (s *SelectorExpr) specialiseNonTypeParam(spec Specialiser, nonTypeParam *GenericNonTypeParam) (Expr, bool) {
	val := spec.NonTypeFor(nonTypeParam)
	if val == nil {
		return s, true
	}
	toEval := *s
	toEval.X = val.Value()
	x, err := CompEvalExprSingle(spec.Fetcher(), &toEval)
	ok := true
	if err != nil {
		ok = spec.Err().AppendAt(s.X.Node(), err)
	}
	return x, ok
}

// Store returns the storage referenced by this expression.
func (s *SelectorExpr) Store() Storage {
	return s.Stor
}

// SourceString returns the GX source code of the expression.
func (s *SelectorExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the selector expression and its base expression.
func (s *SelectorExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
}

func (s *IndexExpr) node() {}

// Node returns the node in the AST tree.
func (s *IndexExpr) Node() ast.Node { return s.Src }

// Type returns the type of the indexed element.
func (s *IndexExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *IndexExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the index expression from file.
func (s *IndexExpr) Refer(file *File) ast.Expr {
	return &ast.IndexExpr{
		X:     s.X.Refer(file),
		Index: s.Index.Refer(file),
	}
}

// Unroll the expression.
func (s *IndexExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return urlr.SubstituteIndex(ev, s)
}

// Store returns a storage for the expression.
func (s *IndexExpr) Store() Storage {
	return &AnonymousStorage{
		Typ: s.Typ,
	}
}

// Specialise an expression.
func (s *IndexExpr) Specialise(spec Specialiser) (Expr, bool) {
	sx := *s
	var xOk, iOk bool
	sx.X, xOk = specialiseExpr(spec, sx.X)
	sx.Index, iOk = specialiseExpr(spec, sx.Index)
	return &sx, xOk && iOk
}

// SourceString returns the GX source code of the expression.
func (s *IndexExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the index expression, its base expression, and its index.
func (s *IndexExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	s.Index.Visit(f)
}

func (s *SpecTypeExpr) node() {}

// Node returns the node in the AST tree.
func (s *SpecTypeExpr) Node() ast.Node { return s.Src }

// Type returns the type of the indexed element.
func (s *SpecTypeExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *SpecTypeExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the specialized type expression from file.
func (s *SpecTypeExpr) Refer(file *File) ast.Expr {
	return &ast.IndexExpr{
		X:     s.X.Refer(file),
		Index: s.Index.Refer(file),
	}
}

// Unroll the expression.
func (s *SpecTypeExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Src, true
}

// Store returns a storage for the expression.
func (s *SpecTypeExpr) Store() Storage {
	return &AnonymousStorage{
		Typ: s.Typ,
	}
}

// SourceString returns the GX source code of the expression.
func (s *SpecTypeExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the generic specialization expression, its base, and its type argument.
func (s *SpecTypeExpr) Visit(f Finder) {
	if !f.Consider(s, s.Src.Pos(), s.Index.Node().End()+1) {
		return
	}
	s.X.Visit(f)
	s.Index.Visit(f)
}

func (s *IndexListExpr) node() {}

// Node returns the node in the AST tree.
func (s *IndexListExpr) Node() ast.Node { return s.Src }

// Type returns the type of the indexed element.
func (s *IndexListExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *IndexListExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the index-list expression from file.
func (s *IndexListExpr) Refer(file *File) ast.Expr {
	return &ast.IndexListExpr{
		X:       s.X.Refer(file),
		Indices: []ast.Expr{s.Indices.Refer(file)},
	}
}

// Unroll the expression.
func (s *IndexListExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, xOk := s.X.Unroll(ev, urlr)
	idx, idxOk := s.Indices.Unroll(ev, urlr)
	return &ast.IndexListExpr{
		X:       x,
		Indices: []ast.Expr{idx},
	}, xOk && idxOk
}

// SourceString returns the GX source code of the expression.
func (s *IndexListExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the index-list expression, its base expression, and its indices.
func (s *IndexListExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	s.Indices.Visit(f)
}

func (s *EinsumExpr) node() {}

// Node returns the node in the AST tree.
func (s *EinsumExpr) Node() ast.Node { return s.Src }

// Type returns the type returned by the einsum.
func (s *EinsumExpr) Type() Type { return s.Typ }

// Expr returns the expression in the source code.
func (s *EinsumExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the einsum expression.
func (s *EinsumExpr) Refer(*File) ast.Expr { return s.Src }

// Unroll the expression.
func (s *EinsumExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Src, ev.Err().Appendf(s.Node(), "cannot unroll einsum statement")
}

// SourceString returns the GX source code of the expression.
func (s *EinsumExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the einsum expression and its operands.
func (s *EinsumExpr) Visit(f Finder) {
	if !considerNode(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	s.Y.Visit(f)
}

func (s *Tuple) node() {}

// Type returns the tuple type.
func (s *Tuple) Type() Type {
	typs := make([]Type, len(s.Exprs))
	for i, expr := range s.Exprs {
		typs[i] = expr.Type()
	}
	var src ast.Expr
	if len(s.Exprs) > 0 {
		src = s.Exprs[0].Expr()
	}
	return &TupleType{
		BaseType: BaseType[ast.Expr]{Src: src},
		Types:    typs,
	}
}

// Node returns the node in the AST tree.
func (s *Tuple) Node() ast.Node {
	if len(s.Exprs) == 0 {
		return nil
	}
	return s.Exprs[0].Node()
}

// Visit traverses the expressions in the tuple.
func (s *Tuple) Visit(f Finder) {
	for _, expr := range s.Exprs {
		expr.Visit(f)
	}
}

// ----------------------------------------------------------------------------
// Storage.

type (
	// AnonymousStorage stores values that have not been labelled
	// (for example, the axis length in [_]float32).
	AnonymousStorage struct {
		Src *ast.Ident
		Typ Type
	}

	// LocalVarStorage is a local variable to which values can be assigned to.
	LocalVarStorage struct {
		Src *ast.Ident
		Typ Type
	}

	// StructFieldStorage is a field in a structure.
	StructFieldStorage struct {
		Sel *SelectorExpr
	}

	// IndexStorage is an index on an element.
	IndexStorage struct {
		Index *IndexExpr
	}

	// FieldStorage is a field to which values can be assigned to.
	FieldStorage struct {
		Field *Field
	}
)

var (
	_ Storage = (*AnonymousStorage)(nil)
	_ Storage = (*LocalVarStorage)(nil)
	_ Storage = (*StructFieldStorage)(nil)
	_ Storage = (*FieldStorage)(nil)
	_ Storage = (*IndexStorage)(nil)
)

func (*AnonymousStorage) node()    {}
func (*AnonymousStorage) storage() {}

// Node returns the node in the AST tree.
func (s *AnonymousStorage) Node() ast.Node { return s.Src }

// Expr returns the expression in the AST tree.
func (s *AnonymousStorage) Expr() ast.Expr { return s.Src }

// Type of the destination of the assignment.
func (s *AnonymousStorage) Type() Type { return s.Typ }

// NameDef returns the identifier identifying the storage.
func (s *AnonymousStorage) NameDef() *ast.Ident {
	return s.Src
}

// Same returns true if the other storage is this storage.
func (s *AnonymousStorage) Same(o Storage) bool {
	return Storage(s) == o
}

// Unroll returns the identifier of the anonymous storage.
func (s *AnonymousStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Src, true
}

// Visit considers the anonymous storage identifier.
func (s *AnonymousStorage) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (*LocalVarStorage) node()    {}
func (*LocalVarStorage) storage() {}

// Node returns the node in the AST tree.
func (s *LocalVarStorage) Node() ast.Node { return s.Src }

// Expr returns the expression in the AST tree.
func (s *LocalVarStorage) Expr() ast.Expr { return s.Src }

// Type of the destination of the assignment.
func (s *LocalVarStorage) Type() Type { return s.Typ }

// NameDef returns the identifier identifying the storage.
func (s *LocalVarStorage) NameDef() *ast.Ident { return s.Src }

// Same returns true if the other storage is this storage.
func (s *LocalVarStorage) Same(o Storage) bool {
	return Storage(s) == o
}

// Unroll returns the identifier of the local variable storage.
func (s *LocalVarStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Src, true
}

// Visit considers the local variable storage identifier.
func (s *LocalVarStorage) Visit(f Finder) {
	considerPtr(f, s, s.Src)
}

func (*StructFieldStorage) node()    {}
func (*StructFieldStorage) storage() {}

// Node returns the node in the AST tree.
func (s *StructFieldStorage) Node() ast.Node { return s.Expr() }

// Expr returns the expression in the AST tree.
func (s *StructFieldStorage) Expr() ast.Expr { return s.Sel.Expr() }

// Type of the destination of the assignment.
func (s *StructFieldStorage) Type() Type { return s.Sel.Type() }

// NameDef returns the identifier identifying the storage.
func (s *StructFieldStorage) NameDef() *ast.Ident { return s.Sel.Src.Sel }

// Same returns true if the other storage is this storage.
func (s *StructFieldStorage) Same(o Storage) bool {
	return Storage(s) == o
}

// Unroll delegates to the underlying SelectorExpr.
func (s *StructFieldStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Sel.Unroll(ev, urlr)
}

// Visit traverses the struct field assignment storage and its base expression.
func (s *StructFieldStorage) Visit(f Finder) {
	if !considerPtr(f, s, s.Sel.Src) {
		return
	}
	s.Sel.X.Visit(f)
}

func (*IndexStorage) node()    {}
func (*IndexStorage) storage() {}

// Node returns the node in the AST tree.
func (s *IndexStorage) Node() ast.Node { return s.Expr() }

// Expr returns the expression in the AST tree.
func (s *IndexStorage) Expr() ast.Expr { return s.Index.Expr() }

// Type of the destination of the assignment.
func (s *IndexStorage) Type() Type { return s.Index.Type() }

// NameDef returns the identifier identifying the storage.
func (s *IndexStorage) NameDef() *ast.Ident {
	return nil
}

// Same returns true if the other storage is this storage.
func (s *IndexStorage) Same(o Storage) bool {
	return Storage(s) == o
}

// Unroll delegates to the underlying IndexExpr.
func (s *IndexStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Index.Unroll(ev, urlr)
}

// Visit traverses the index assignment storage, its base expression, and its index.
func (s *IndexStorage) Visit(f Finder) {
	if !considerPtr(f, s, s.Index.Src) {
		return
	}
	s.Index.X.Visit(f)
	s.Index.Index.Visit(f)
}

func (*FieldStorage) node()    {}
func (*FieldStorage) storage() {}

// Node returns the node in the AST tree.
func (s *FieldStorage) Node() ast.Node {
	return s.Field.Node()
}

// Type of the destination of the assignment.
func (s *FieldStorage) Type() Type { return s.Field.Type() }

// NameDef returns the identifier identifying the storage.
func (s *FieldStorage) NameDef() *ast.Ident { return s.Field.Name }

// Same returns true if the other storage is this storage.
func (s *FieldStorage) Same(o Storage) bool {
	oT, ok := o.(*FieldStorage)
	if !ok {
		return false
	}
	return s.Field.Origin() == oT.Field.Origin()
}

// Unroll returns the name of the field.
func (s *FieldStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.Field.Name, true
}

// String representing the receiver for debugging.
func (s *FieldStorage) String() string {
	return fmt.Sprintf("%T: %s %s", s, s.Field.Name.Name, s.Type().ReferString(nil))
}

// Visit considers the field storage node.
func (s *FieldStorage) Visit(f Finder) {
	considerNode(f, s, s.Node())
}

// ----------------------------------------------------------------------------
// Statements.
type (
	// BlockStmt is a braced statement list.
	BlockStmt struct {
		Src  *ast.BlockStmt
		List []Stmt
	}

	// Stmt is a statement that performs an action.
	// No value is being returned.
	Stmt interface {
		Node
		StringSourcer

		// stmtNode marks a structure as a statement structure.
		stmtNode()

		// Unroll the statement.
		Unroll(Fetcher, Unroller) (ast.Stmt, bool)
	}

	// ReturnStmt is a return statement in a function.
	ReturnStmt struct {
		Src     *ast.ReturnStmt
		Results []Expr
	}

	// CallExpr is a call expression such as a function or a macro.
	CallExpr interface {
		Expr
		Call() *ast.CallExpr
		FuncCall() *FuncCallExpr
	}

	// AssignCallStmt assigns the results of a function call returning more than one value to variables.
	AssignCallStmt struct {
		Src  *ast.AssignStmt
		Call CallExpr
		List []*AssignCallResult
	}

	// AssignExpr assigns an expression to a Assignable node.
	AssignExpr struct {
		Storage
		X Expr
	}

	// AssignCallResult assigns the result of a function call.
	AssignCallResult struct {
		Storage
		Call        CallExpr
		ResultIndex int
	}

	// AssignExprStmt assigns the results of expressions (possibly functions returning one value) to variables.
	AssignExprStmt struct {
		Src  *ast.AssignStmt
		List []*AssignExpr
	}

	// UnrollStmt is a range statement in for loops that has been unrolled by the compiler.
	UnrollStmt struct {
		Range  *RangeStmt
		Bodies []*BlockStmt
	}

	// RangeStmt is a range statement in for loops.
	RangeStmt struct {
		Src        *ast.RangeStmt
		Key, Value Storage
		X          Expr
		Body       *BlockStmt
	}

	// IfStmt is a if Statements.
	IfStmt struct {
		Src  *ast.IfStmt
		Init Stmt
		Cond Expr
		Body *BlockStmt
		Else Stmt
	}

	// ExprStmt is a statement evaluating an expression with no return result.
	ExprStmt struct {
		Src *ast.ExprStmt
		X   Expr
	}

	// DeclStmt represents a statement that contains `var` declarations.
	DeclStmt struct {
		Src   ast.Node
		Decls []*VarSpec
	}
)

var (
	_ Stmt = (*BlockStmt)(nil)
	_ Stmt = (*ReturnStmt)(nil)
	_ Stmt = (*AssignCallStmt)(nil)
	_ Stmt = (*AssignExprStmt)(nil)
	_ Stmt = (*RangeStmt)(nil)
	_ Stmt = (*IfStmt)(nil)
	_ Stmt = (*ExprStmt)(nil)
	_ Stmt = (*DeclStmt)(nil)

	_ StorageWithValue = (*AssignExpr)(nil)
	_ StorageWithValue = (*AssignCallResult)(nil)
)

func (*BlockStmt) stmtNode() {}
func (*BlockStmt) node()     {}

// Node returns the node in the AST tree.
func (s *BlockStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *BlockStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	return s.UnrollBlock(ev, urlr)
}

// UnrollBlock unrolls a block statement.
func (s *BlockStmt) UnrollBlock(ev Fetcher, urlr Unroller) (*ast.BlockStmt, bool) {
	list := make([]ast.Stmt, len(s.List))
	ok := true
	for i, stmt := range s.List {
		var stmtOk bool
		list[i], stmtOk = stmt.Unroll(ev, urlr)
		ok = ok && stmtOk
	}
	src := *s.Src
	src.List = list
	return &src, ok
}

// SourceString returns the GX source code of the block.
func (s *BlockStmt) SourceString(from *File) string {
	stmts := make([]string, len(s.List))
	for i, stmt := range s.List {
		stmts[i] = stmt.SourceString(from)
	}
	return strings.Join(stmts, "\n") + "\n"
}

// Visit traverses the block statement and its child statements.
func (s *BlockStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	for _, child := range s.List {
		child.Visit(f)
	}
}

func (*ReturnStmt) stmtNode() {}
func (*ReturnStmt) node()     {}

// Node returns the node in the AST tree.
func (s *ReturnStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *ReturnStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	results := make([]ast.Expr, len(s.Results))
	ok := true
	for i, x := range s.Results {
		var xOk bool
		results[i], xOk = x.Unroll(ev, urlr)
		ok = ok && xOk
	}
	return &ast.ReturnStmt{Results: results}, ok
}

// Type of the result being returned.
func (s *ReturnStmt) Type() Type {
	types := make([]Type, len(s.Results))
	for i, expr := range s.Results {
		types[i] = expr.Type()
	}
	return &TupleType{
		BaseType: BaseType[ast.Expr]{},
		Types:    types,
	}
}

// SourceString returns the GX source code of the expression.
func (s *ReturnStmt) SourceString(from *File) string {
	vals := make([]string, len(s.Results))
	for i, res := range s.Results {
		vals[i] = res.SourceString(from)
	}
	return "return " + strings.Join(vals, ", ")
}

// Visit traverses the return statement and its result expressions.
func (s *ReturnStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	for _, res := range s.Results {
		res.Visit(f)
	}
}

func (*AssignCallStmt) stmtNode() {}
func (*AssignCallStmt) node()     {}

// SourceString returns the GX source code of the expression.
func (s *AssignCallStmt) SourceString(from *File) string {
	assigned := make([]string, len(s.List))
	for i, v := range s.List {
		assigned[i] = v.NameDef().Name
	}
	return fmt.Sprintf("%s := %s", strings.Join(assigned, ", "), s.Call.SourceString(from))
}

// Node returns the node in the AST tree.
func (s *AssignCallStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *AssignCallStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	rhs, ok := s.Call.Unroll(ev, urlr)
	lhs := make([]ast.Expr, len(s.List))
	for i, li := range s.List {
		lhs[i] = li.NameDef()
	}
	return &ast.AssignStmt{
		Lhs: lhs,
		Tok: s.Src.Tok,
		Rhs: []ast.Expr{rhs},
	}, ok
}

// Visit traverses the multi-value call assignment statement.
func (s *AssignCallStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	for i, res := range s.List {
		res.visitWithAST(f, s.Src.Lhs[i])
	}
	s.Call.Visit(f)
}

func (*AssignExprStmt) stmtNode() {}
func (*AssignExprStmt) node()     {}

// Node returns the node in the AST tree.
func (s *AssignExprStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *AssignExprStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	lhs := make([]ast.Expr, len(s.List))
	rhs := make([]ast.Expr, len(s.List))
	ok := true
	for i, pair := range s.List {
		var liOk bool
		lhs[i], liOk = pair.Storage.Unroll(ev, urlr)
		var riOk bool
		rhs[i], riOk = pair.X.Unroll(ev, urlr)
		ok = ok && liOk && riOk
	}
	src := *s.Src
	src.Lhs = lhs
	src.Rhs = rhs
	if !ok || s.Src.Tok == token.ASSIGN || s.Src.Tok == token.DEFINE {
		return &src, ok
	}
	rhsT, err := cast.To[*ast.BinaryExpr](src.Rhs[0])
	if err != nil {
		return &src, ev.Err().AppendAt(s.Node(), err)
	}
	src.Rhs = []ast.Expr{rhsT.Y}
	return &src, true
}

// SourceString returns the GX source code of the expression.
func (s *AssignExprStmt) SourceString(from *File) string {
	assigned := make([]string, len(s.List))
	exprs := make([]string, len(s.List))
	for i, v := range s.List {
		assigned[i] = v.NameDef().Name
		exprs[i] = v.X.SourceString(from)
	}
	return fmt.Sprintf("%s %s %s", strings.Join(assigned, ", "), s.Src.Tok, strings.Join(exprs, ", "))
}

// Visit traverses the expression assignment statement.
func (s *AssignExprStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	isOpAssign := s.Src.Tok != token.ASSIGN && s.Src.Tok != token.DEFINE
	for i, assign := range s.List {
		assign.visitWithAST(f, s.Src.Lhs[i], s.Src.Rhs[i], isOpAssign)
	}
}

func (*RangeStmt) stmtNode() {}
func (*RangeStmt) node()     {}

// SourceString returns the GX source code of the expression.
func (*RangeStmt) SourceString(*File) string {
	return "RangeStmt"
}

// Node returns the node in the AST tree.
func (s *RangeStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *RangeStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	x, xOk := s.X.Unroll(ev, urlr)
	body, bodyOk := s.Body.UnrollBlock(ev, urlr)
	return &ast.RangeStmt{
		Key:   s.Key.NameDef(),
		Value: s.Value.NameDef(),
		X:     x,
		Body:  body,
		Tok:   s.Src.Tok,
	}, xOk && bodyOk
}

// Visit traverses the range statement, its loop variables, target, and body.
func (s *RangeStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.visitRangeParts(f)
}

func (s *RangeStmt) visitRangeParts(f Finder) {
	if s.Key != nil {
		considerNode(f, s.Key, s.Src.Key)
	}
	if s.Value != nil {
		considerNode(f, s.Value, s.Src.Value)
	}
	s.X.Visit(f)
	s.Body.Visit(f)
}

func (*UnrollStmt) stmtNode() {}
func (*UnrollStmt) node()     {}

// SourceString returns the GX source code of the expression.
func (*UnrollStmt) SourceString(*File) string {
	return "UnrollStmt"
}

// Node returns the node in the AST tree.
func (s *UnrollStmt) Node() ast.Node { return s.Range.Src }

// Unroll the statement.
func (s *UnrollStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	return s.Range.Unroll(ev, urlr)
}

// Visit traverses the unrolled range statement using its source range definition.
func (s *UnrollStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Range.Src) {
		return
	}
	s.Range.visitRangeParts(f)
}

func (*IfStmt) stmtNode() {}
func (*IfStmt) node()     {}

// Node returns the node in the AST tree.
func (s *IfStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *IfStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	src := &ast.IfStmt{}
	initOk := true
	if s.Init != nil {
		src.Init, initOk = s.Init.Unroll(ev, urlr)
	}
	var condOk bool
	src.Cond, condOk = s.Cond.Unroll(ev, urlr)
	var bodyOk bool
	src.Body, bodyOk = s.Body.UnrollBlock(ev, urlr)
	elseOk := true
	if s.Else != nil {
		src.Else, elseOk = s.Else.Unroll(ev, urlr)
	}
	return src, initOk && condOk && bodyOk && elseOk
}

// SourceString returns the GX source code of the expression.
func (s *IfStmt) SourceString(from *File) string {
	initS := ""
	if s.Init != nil {
		initS = s.Init.SourceString(from) + ";"
	}
	condS := s.Cond.SourceString(from)
	bodyS := gxfmt.Indent(s.Body.SourceString(from))
	elseS := ""
	if s.Else != nil {
		elseS = fmt.Sprintf(" else {\n%s}", gxfmt.Indent(s.Else.SourceString(from)))
	}
	return fmt.Sprintf("if %s%s {\n%s}%s\n", initS, condS, bodyS, elseS)
}

// Visit traverses the if statement, its init, condition, body, and else branch.
func (s *IfStmt) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	if s.Init != nil {
		s.Init.Visit(f)
	}
	s.Cond.Visit(f)
	s.Body.Visit(f)
	if s.Else != nil {
		s.Else.Visit(f)
	}
}

func (*ExprStmt) stmtNode() {}
func (*ExprStmt) node()     {}

// Node returns the node in the AST tree.
func (s *ExprStmt) Node() ast.Node { return s.Src }

// Unroll the statement.
func (s *ExprStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	x, ok := s.X.Unroll(ev, urlr)
	return &ast.ExprStmt{X: x}, ok
}

// SourceString returns the GX source code of the expression.
func (s *ExprStmt) SourceString(from *File) string {
	return s.X.SourceString(from)
}

// Visit traverses the expression inside the expression statement.
func (s *ExprStmt) Visit(f Finder) {
	s.X.Visit(f)
}

func (*DeclStmt) node() {}

// Node returns the original source node, satisfying the Node interface part of Stmt.
func (s *DeclStmt) Node() ast.Node { return s.Src }

func (*DeclStmt) stmtNode() {}

// SourceString returns the GX source code of the expression.
func (s *DeclStmt) SourceString(*File) string {
	return "DeclStmt"
}

// Unroll the statement.
func (s *DeclStmt) Unroll(ev Fetcher, urlr Unroller) (ast.Stmt, bool) {
	return nil, ev.Err().Appendf(s.Src, "cannot unroll declaration statement: not supported")
}

// Visit traverses the local variable declaration statement.
func (s *DeclStmt) Visit(f Finder) {
	if !considerNode(f, s, s.Src) {
		return
	}
	for _, vr := range s.Decls {
		vr.Visit(f)
	}
}

func (*AssignExpr) storageValue() {}

// Value returns the expression stored in the storage.
func (a *AssignExpr) Value(Expr) Expr {
	return a.X
}

// Visit traverses the assignment target and assigned expression.
func (a *AssignExpr) Visit(f Finder) {
	a.visitWithAST(f, a.Node(), nil, false)
}

func (a *AssignExpr) visitWithAST(f Finder, lhs ast.Node, rhs ast.Expr, isOpAssign bool) {
	considerNode(f, a, lhs)
	visitAssignTargetStorage(f, a.Storage)
	if a.X == nil {
		return
	}
	if isOpAssign {
		a.X.(*BinaryExpr).Y.Visit(f)
		return
	}
	considerNode(f, a.X, rhs)
	a.X.Visit(f)
}

func (*AssignCallResult) storageValue() {}

// Value returns the expression stored in the storage.
func (a *AssignCallResult) Value(Expr) Expr {
	return &IndexExpr{
		Src: &ast.IndexExpr{X: a.Call.Call()},
		X:   a.Call,
		Typ: a.Type(),
		Index: &NumberCastExpr{
			X: &NumberInt{
				Src: &ast.BasicLit{},
				Val: big.NewInt(int64(a.ResultIndex)),
			},
			Typ: IntType(),
		},
	}
}

// Visit traverses the call result assignment target.
func (a *AssignCallResult) Visit(f Finder) {
	a.visitWithAST(f, a.Node())
}

func (a *AssignCallResult) visitWithAST(f Finder, lhs ast.Node) {
	considerNode(f, a, lhs)
	visitAssignTargetStorage(f, a.Storage)
}

// Blank characters when an identifier is not needed.
const Blank = "_"

// ValidName returns true if a name is a valid identifier.
func ValidName(n string) bool {
	return n != Blank && n != ""
}

// ValidIdent returns true if the ident points to a valid identifier.
func ValidIdent(ident *ast.Ident) bool {
	return ident != nil && ValidName(ident.Name)
}

// Shape returns the data type and axes of an array.
// An invalid data type is returned if the type is not a container.
// A slice returns a nil rank.
func Shape(tp Type) (ArrayRank, Type) {
	if tp.Kind() == irkind.Unknown {
		return nil, tp
	}
	switch tpT := tp.(type) {
	case ArrayType:
		return tpT.Rank(), tpT.DataType()
	case *NamedType:
		return Shape(tpT.Underlying.Val())
	case *SliceType:
		return nil, tpT.DType.Val()
	default:
		return nil, InvalidType()
	}
}

// ToArrayTypeGivenShape converts a type to the underlying array type.
// Returns an error with the array type does not match the shape.
func ToArrayTypeGivenShape(from *File, typ Type, sh shapes.Shape) (ArrayType, error) {
	under := Underlying(typ)
	array, ok := under.(ArrayType)
	if !ok {
		return nil, errors.Errorf("cannot create array value: type %s has underlying type %s but want array type", typ.ReferString(from), under.ReferString(from))
	}
	dtype := array.DataType()
	if !IsDataType(dtype) {
		return array, errors.Errorf("cannot create an array of %s", dtype.ReferString(from))
	}
	dt := dtype.Kind().DType()
	if dt != sh.DType && !(dtype.Kind() == irkind.Int && sh.DType == dtypes.Int64) {
		return array, errors.Errorf("cannot create array value: type %s has data type %s but shape has data type %s", typ.ReferString(from), dt, sh.DType.String())
	}
	return array, nil
}

func fullName(f PkgFunc) string {
	return f.File().Package.Path() + "." + f.Name()
}

// MethodByName returns a method given its name, or nil if not method has that name.
func MethodByName(typ TypeMethods, name string) PkgFunc {
	for _, method := range typ.Methods() {
		if method.Name() == name {
			return method
		}
	}
	return nil
}
