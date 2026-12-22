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

package ir

import (
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/src/gx/ast"
)

// SliceLitExpr is a slice literal.
type SliceLitExpr struct {
	Src  ast.Expr
	Typ  Type
	Elts []Expr
}

var (
	_ ExprUnpacker       = (*SliceLitExpr)(nil)
	_ ExprWithSpecialise = (*SliceLitExpr)(nil)
	_ VarArgsIndexer     = (*SliceLitExpr)(nil)
)

func (s *SliceLitExpr) node() {}

// Node returns the node in the AST tree.
func (s *SliceLitExpr) Node() ast.Node { return s.Src }

// Unroll the expression.
func (s *SliceLitExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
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

// Type returns the type returned by the function call.
func (s *SliceLitExpr) Type() Type { return s.Typ }

// Expr returns the AST expression.
func (s *SliceLitExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the slice literal from file.
func (s *SliceLitExpr) Refer(file *File) ast.Expr {
	elts := make([]ast.Expr, len(s.Elts))
	for i, elt := range s.Elts {
		elts[i] = elt.Refer(file)
	}
	return &ast.CompositeLit{
		Type: s.Typ.Refer(file),
		Elts: elts,
	}
}

// Unpack the slice literal expressions.
func (s *SliceLitExpr) Unpack() []Expr { return s.Elts }

// Specialise the slice literal expression.
func (s *SliceLitExpr) Specialise(spec Specialiser) (Expr, bool) {
	elts := make([]Expr, len(s.Elts))
	for i, elt := range s.Elts {
		elts[i], _ = specialiseExpr(spec, elt)
	}
	return &SliceLitExpr{
		Src:  s.Src,
		Typ:  s.Typ,
		Elts: elts,
	}, true
}

// IndexForVarArgs returns the expression at the ith position.
func (s *SliceLitExpr) IndexForVarArgs(errapp ErrSource, i int) (Expr, bool) {
	if i >= len(s.Elts) {
		return InvalidIdent, false
	}
	return s.Elts[i], true
}

// SourceString returns the GX source code of the node.
func (s *SliceLitExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Visit traverses the slice literal expression, its type, and its elements.
func (s *SliceLitExpr) Visit(f Finder) {
	comp, ok := s.Src.(*ast.CompositeLit)
	if !ok || !considerPtr(f, s, comp) {
		return
	}
	visitTypeRef(f, s.Typ, comp.Type)
	for _, elt := range s.Elts {
		elt.Visit(f)
	}
}

// SliceAxis represents slice bounds and optional stride along a single axis.
// GX intentionally uses [ast.SliceExpr.Max] (Go's maximum slice capacity
// field) to hold the stride expression in the AST.
type SliceAxis struct {
	Src    *ast.SliceExpr
	Low    Expr
	High   Expr
	Stride Expr
}

// SliceExpr is a slice expression to select elements in a sliceable elements.
type SliceExpr struct {
	Src  *ast.SliceExpr
	X    Expr
	Axes []SliceAxis
	Typ  Type
}

var (
	_ Expr               = (*SliceExpr)(nil)
	_ ExprWithSpecialise = (*SliceExpr)(nil)
	_ Expr               = (*SliceLitExpr)(nil)
)

func (s *SliceExpr) node() {}

// Node returns the node in the AST tree.
func (s *SliceExpr) Node() ast.Node { return s.Src }

func unrollOptionalExpr(ev Fetcher, urlr Unroller, x Expr) (ast.Expr, bool) {
	if x == nil {
		return nil, true
	}
	return x.Unroll(ev, urlr)
}

func referOptionalExpr(file *File, x Expr) ast.Expr {
	if x == nil {
		return nil
	}
	return x.Refer(file)
}

func sliceAxisAST(x, low, high, stride ast.Expr, src *ast.SliceExpr) *ast.SliceExpr {
	return &ast.SliceExpr{
		X:      x,
		Low:    low,
		High:   high,
		Max:    stride,
		Slice3: stride != nil || (src != nil && src.Slice3),
	}
}

// Unroll the expression.
func (s *SliceExpr) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	res, ok := s.X.Unroll(ev, urlr)
	for _, ax := range s.Axes {
		low, lowOk := unrollOptionalExpr(ev, urlr, ax.Low)
		high, highOk := unrollOptionalExpr(ev, urlr, ax.High)
		stride, strideOk := unrollOptionalExpr(ev, urlr, ax.Stride)
		res = sliceAxisAST(res, low, high, stride, ax.Src)
		ok = ok && lowOk && highOk && strideOk
	}
	return res, ok
}

// Type returns the type of the slice expression.
func (s *SliceExpr) Type() Type { return s.Typ }

// Specialise the slice expression.
func (s *SliceExpr) Specialise(spec Specialiser) (Expr, bool) {
	x, ok := specialiseExpr(spec, s.X)
	axes := make([]SliceAxis, len(s.Axes))
	for i, ax := range s.Axes {
		low, lowOk := specialiseExpr(spec, ax.Low)
		high, highOk := specialiseExpr(spec, ax.High)
		stride, strideOk := specialiseExpr(spec, ax.Stride)
		axes[i] = SliceAxis{
			Src:    ax.Src,
			Low:    low,
			High:   high,
			Stride: stride,
		}
		ok = ok && lowOk && highOk && strideOk
	}
	typ, typOk := s.Typ.Specialise(spec)
	return &SliceExpr{
		Src:  s.Src,
		X:    x,
		Axes: axes,
		Typ:  typ,
	}, ok && typOk
}

// Expr returns the AST expression.
func (s *SliceExpr) Expr() ast.Expr { return s.Src }

// Refer returns an AST expression referencing the slice expression from file.
func (s *SliceExpr) Refer(file *File) ast.Expr {
	res := s.X.Refer(file)
	for _, ax := range s.Axes {
		res = sliceAxisAST(
			res,
			referOptionalExpr(file, ax.Low),
			referOptionalExpr(file, ax.High),
			referOptionalExpr(file, ax.Stride),
			ax.Src,
		)
	}
	return res
}

// SourceString returns the GX source code of the node.
func (s *SliceExpr) SourceString(from *File) string {
	return gxfmt.Format(s.Refer(from))
}

// Store returns a storage for the expression.
func (s *SliceExpr) Store() Storage {
	return &AnonymousStorage{
		Typ: s.Type(),
	}
}

// Visit traverses the slice expression, its base, its bounds, and its strides.
func (s *SliceExpr) Visit(f Finder) {
	if !considerPtr(f, s, s.Src) {
		return
	}
	s.X.Visit(f)
	for _, ax := range s.Axes {
		for _, expr := range [3]Expr{ax.Low, ax.High, ax.Stride} {
			if expr != nil {
				expr.Visit(f)
			}
		}
	}
}
