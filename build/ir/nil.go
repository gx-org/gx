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
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/src/gx/ast"
)

// nilType is the type returned by function with no results.
type nilType struct {
	distinctType
}

// NilType returns the type for the nil identifier.
func NilType() Type {
	return nilT
}

// Nil implements the storage for the nil keyword.
type Nil struct {
	Src *ast.Ident
}

var _ Storage = (*Nil)(nil)

func (*Nil) node()    {}
func (*Nil) storage() {}

// Node returns the AST node of the storage.
func (n *Nil) Node() ast.Node {
	return n.Src
}

// NameDef returns the identifier of the storage.
func (n *Nil) NameDef() *ast.Ident {
	return n.Src
}

// Same returns true if the other storage is a nil storage as well.
func (*Nil) Same(other Storage) bool {
	_, ok := other.(*Nil)
	return ok
}

// Unroll returns the nil identifier.
func (n *Nil) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return n.Src, true
}

// Type of the Nil storage.
func (*Nil) Type() Type {
	return NilType()
}

// Visit considers the nil storage identifier.
func (n *Nil) Visit(f Finder) {
	considerPtr(f, n, n.Src)
}

// NilCastExpr casts nil to a given type.
type NilCastExpr struct {
	X   Expr
	Typ Type
}

var _ Expr = (*NilCastExpr)(nil)

func (*NilCastExpr) node() {}

// Node returns the AST node of the storage.
func (n *NilCastExpr) Node() ast.Node {
	return n.X.Node()
}

// SourceString returns a string representing the expression.
func (n *NilCastExpr) SourceString(from *File) string {
	return gxfmt.Format(n.Refer(from))
}

// Expr returns the syntax tree of the expression.
func (n *NilCastExpr) Expr() ast.Expr {
	return n.X.Expr()
}

// Refer returns an AST expression referencing the cast nil expression from file.
func (n *NilCastExpr) Refer(file *File) ast.Expr {
	return n.X.Refer(file)
}

// Type of the expression.
func (n *NilCastExpr) Type() Type {
	return n.Typ
}

// Unroll the expression.
func (n *NilCastExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	x, ok := n.X.Unroll(ev, urlr)
	return &ast.CallExpr{
		Fun:  n.Typ.Refer(ev.File()),
		Args: []ast.Expr{x},
	}, ok
}

// Visit traverses the underlying expression of a nil cast.
func (n *NilCastExpr) Visit(f Finder) {
	n.X.Visit(f)
}
