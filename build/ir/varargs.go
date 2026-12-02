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

package ir

import (
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
)

// VarArgsType represents a type defined by a varargs expression.
type VarArgsType struct {
	Src *ast.Ellipsis
	Typ *SliceType
}

var _ SlicerType = (*VarArgsType)(nil)

func (*VarArgsType) node()         {}
func (*VarArgsType) storage()      {}
func (*VarArgsType) storageValue() {}

// Refer returns an AST expression referencing the varargs type from file.
func (tp *VarArgsType) Refer(file *File) ast.Expr {
	return &ast.Ellipsis{
		Ellipsis: 1,
		Elt:      tp.Typ.DType.Val().Refer(file),
	}
}

// Node returns the node in the AST tree.
func (tp *VarArgsType) Node() ast.Node {
	return tp.Src
}

// Same returns true if the other storage is this storage.
func (tp *VarArgsType) Same(Storage) bool {
	return false
}

// NameDef returns the name defining the storage.
func (*VarArgsType) NameDef() *ast.Ident {
	return nil
}

// Value returns the value of the type.
func (tp *VarArgsType) Value(x Expr) Expr {
	return TypeExpr(x.Expr(), tp)
}

// Kind of the type.
func (tp *VarArgsType) Kind() irkind.Kind {
	return tp.Typ.Kind()
}

// Type returns the type of the varargs type.
func (tp *VarArgsType) Type() Type {
	return MetaType()
}

// ElementType returns the type of the variable argument.
func (tp *VarArgsType) ElementType() (Type, bool) {
	return tp.Typ.ElementType()
}

// Equal returns true if other is the same type.
func (tp *VarArgsType) Equal(tpcmp TypeEval, target Type) (bool, error) {
	return tp.Typ.Equal(tpcmp, target)
}

// AssignableTo reports whether a value of the type can be assigned to another.
func (tp *VarArgsType) AssignableTo(tpcmp TypeEval, target Type) (bool, error) {
	return tp.Typ.AssignableTo(tpcmp, target)
}

// ConvertibleTo reports whether a value of the type can be converted to another
// (using static type casting).
func (tp *VarArgsType) ConvertibleTo(tpcmp TypeEval, target Type) (bool, error) {
	return tp.Typ.ConvertibleTo(tpcmp, target)
}

// IndexForVarArgs builds a type specific to a var arg position.
func (tp *VarArgsType) IndexForVarArgs(errsrc ErrSource, i int) (Type, bool) {
	return tp.Typ.DType.Val().IndexForVarArgs(errsrc, i)
}

// Specialise a type to a given target.
func (tp *VarArgsType) Specialise(spec Specialiser) (Type, bool) {
	return tp.Typ.Specialise(spec)
}

// Instantiate a type to a given target.
func (tp *VarArgsType) Instantiate(ev Fetcher, spec Instantiator) (Type, bool) {
	return tp, true
}

// UnifyWith recursively unifies a type parameters with types.
func (tp *VarArgsType) UnifyWith(uni Unifier, typ Type) bool {
	return tp.Typ.DType.Val().UnifyWith(uni, typ)
}

// Unroll returns an error because varargs types do not support unrolling.
func (tp *VarArgsType) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().AppendInternalf(tp.Src, "%T does not support unrolling", tp)
}

// DefineString returns a reference to the type given a file context.
func (tp *VarArgsType) DefineString(from *File) string {
	return "..." + tp.Typ.DType.SourceString(from)
}

// ReferString returns the GX source to refer to the type.
func (tp *VarArgsType) ReferString(from *File) string {
	return tp.DefineString(from)
}

// Visit traverses the varargs type and its element type.
func (tp *VarArgsType) Visit(f Finder) {
	if !considerPtr(f, tp, tp.Src) {
		return
	}
	tp.Typ.DType.visitWithAST(f, tp.Src.Elt)
}

// VarArgsExpr represents a type expression to represent a varargs type.
type VarArgsExpr struct {
	Elt *VarArgsType
}

var _ Expr = (*VarArgsExpr)(nil)

func (*VarArgsExpr) node() {}

// Node returns the node in the AST tree.
func (expr *VarArgsExpr) Node() ast.Node {
	return expr.Elt.Node()
}

// Unroll the expression.
func (expr *VarArgsExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().Appendf(expr.Node(), "cannot unroll %T", expr)
}

// Expr returns the source of the expression.
func (expr *VarArgsExpr) Expr() ast.Expr {
	return expr.Elt.Src
}

// Refer returns an AST expression referencing the varargs type expression from file.
func (expr *VarArgsExpr) Refer(file *File) ast.Expr {
	return expr.Elt.Refer(file)
}

// Type returns the type of the expression.
func (expr *VarArgsExpr) Type() Type {
	return expr.Elt.Type()
}

// SourceString returns the GX source code of the expression.
func (expr *VarArgsExpr) SourceString(from *File) string {
	return gxfmt.Format(expr.Refer(from))
}

// Visit traverses the varargs type expression.
func (expr *VarArgsExpr) Visit(f Finder) {
	expr.Elt.Visit(f)
}

// VarArgsIndexer is an expression able to add an index to access a generic varargs non-type parameter.
type VarArgsIndexer interface {
	Expr
	IndexForVarArgs(errsrc ErrSource, i int) (Expr, bool)
}

func varArgsIndexExpr(errsrc ErrSource, i int, x Expr) (Expr, bool) {
	xSpec, canIndex := x.(VarArgsIndexer)
	if !canIndex {
		return x, true
	}
	return xSpec.IndexForVarArgs(errsrc, i)
}

// VarArgsIndex index an expression with a var args index.
type VarArgsIndex struct {
	X      Expr
	EltTyp Type
}

var (
	_ ExprWithSpecialise = (*VarArgsIndex)(nil)
	_ VarArgsIndexer     = (*VarArgsIndex)(nil)
)

func (*VarArgsIndex) node() {}

// Node in the source code representing the expression.
func (s *VarArgsIndex) Node() ast.Node {
	return s.X.Node()
}

// SourceString returns a GX code source string.
func (s *VarArgsIndex) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// IndexForVarArgs returns the expression at the ith position.
func (s *VarArgsIndex) IndexForVarArgs(errsrc ErrSource, i int) (Expr, bool) {
	return varArgsIndexExpr(errsrc, i, s.X)
}

// Specialise the expression.
func (s *VarArgsIndex) Specialise(spec Specialiser) (Expr, bool) {
	r := *s
	var ok bool
	r.X, ok = specialiseExpr(spec, s.X)
	return &r, ok
}

// Unroll the expression.
func (s *VarArgsIndex) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return nil, ev.Err().Appendf(s.Node(), "cannot unroll %T", s)
}

// UnifyWith recursively unifies a type parameters with types.
func (s *VarArgsIndex) UnifyWith(uni Unifier, targets []AxisLengths) ([]AxisLengths, bool) {
	return unifyExpr(uni, targets, s.X)
}

// Expr returns the syntax tree of the expression.
func (s *VarArgsIndex) Expr() ast.Expr {
	return s.X.Expr()
}

// Refer returns an AST expression referencing the indexed varargs expression from file.
func (s *VarArgsIndex) Refer(file *File) ast.Expr {
	return s.X.Refer(file)
}

// Type of the expression.
func (s *VarArgsIndex) Type() Type {
	return s.EltTyp
}

// Visit traverses the indexed varargs expression.
func (s *VarArgsIndex) Visit(f Finder) {
	s.X.Visit(f)
}
