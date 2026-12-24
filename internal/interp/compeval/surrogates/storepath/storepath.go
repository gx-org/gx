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

// Package storepath keeps track of storage path to distingued surrogate values from one another.
package storepath

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

// Path to a store.
type Path interface {
	ir.WithStore
	// Parent of the path.
	Parent() Path
	// Same returns true if the paths are the same.
	Same(Path) bool
	// Expr returns the IR expression.
	Expr() ir.Expr
	// SourceString returns the path as a string.
	SourceString(from *ir.File) string
}

type unique struct {
	x ir.Expr
}

// NewUnique returns a new unique source path that is different from everything else except itself.
func NewUnique(el ir.Element) (Path, error) {
	x, err := ir.ToSingleExpr(nil, nil, el)
	return &unique{x: x}, err
}

// NewUniqueIR returns a new unique source path given an IR expressions.
func NewUniqueIR(x ir.Expr) Path {
	return &unique{x: x}
}

func (p *unique) Same(other Path) bool {
	otherT, isRoot := other.(*unique)
	if !isRoot {
		return false
	}
	return p == otherT
}

func (*unique) Parent() Path {
	return nil
}

func (p *unique) Expr() ir.Expr {
	return p.x
}

func (p *unique) Store() ir.Storage {
	return nil
}

func (p *unique) SourceString(from *ir.File) string {
	return p.x.SourceString(from)
}

// typeIndex is a type indexed by a field index (e.g. S[k]).
type typeIndex struct {
	x     *ir.IndexExpr
	index Path
}

// NewTypeIndex returns a path indexing a type with a field index given its path.
func NewTypeIndex(x *ir.IndexExpr, index Path) Path {
	return &typeIndex{x: x, index: index}
}

func (p *typeIndex) Same(other Path) bool {
	otherT, ok := other.(*typeIndex)
	if !ok {
		return false
	}
	return p.index.Same(otherT.index)
}

func (p *typeIndex) Expr() ir.Expr {
	return p.x
}

func (*typeIndex) Parent() Path {
	return nil
}

func (*typeIndex) Store() ir.Storage {
	return nil
}

func (p *typeIndex) SourceString(from *ir.File) string {
	return p.x.SourceString(from)
}

// Key identifies an index or slice bound within a Path.
type Key interface {
	Same(Key) bool
}

func sameKey(a, b Key) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Same(b)
}

func isNilAST(expr ast.Expr) bool {
	if expr == nil {
		return true
	}
	v := reflect.ValueOf(expr)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func astExpr(e ir.Expr) ast.Expr {
	if e == nil {
		return nil
	}
	if src := e.Expr(); !isNilAST(src) {
		return src
	}
	return e.Refer(nil)
}

type sliceIndex struct {
	parent    Path
	src       *ast.IndexExpr
	indexExpr ir.Expr
	key       Key
	typ       ir.Type
}

// NewSliceIndex returns a path indexing a slice given a parent path, AST source, index expression, key, and result type.
func NewSliceIndex(parent Path, src *ast.IndexExpr, indexExpr ir.Expr, key Key, typ ir.Type) Path {
	return &sliceIndex{parent: parent, src: src, indexExpr: indexExpr, key: key, typ: typ}
}

func (p *sliceIndex) Same(other Path) bool {
	otherT, ok := other.(*sliceIndex)
	return ok && p.key.Same(otherT.key) && p.parent.Same(otherT.parent)
}

func (p *sliceIndex) Expr() ir.Expr {
	parentExpr := p.parent.Expr()
	var src ast.IndexExpr
	if p.src != nil {
		src = *p.src
	}
	src.X = astExpr(parentExpr)
	src.Index = astExpr(p.indexExpr)
	return &ir.IndexExpr{Src: &src, X: parentExpr, Index: p.indexExpr, Typ: p.typ}
}

func (p *sliceIndex) Parent() Path                      { return p.parent }
func (*sliceIndex) Store() ir.Storage                   { return nil }
func (p *sliceIndex) SourceString(from *ir.File) string { return p.Expr().SourceString(from) }

// SliceAxis describes a single slice axis in a sliceRange path.
type SliceAxis struct {
	Src        *ast.SliceExpr
	LowExpr    ir.Expr
	HighExpr   ir.Expr
	StrideExpr ir.Expr
	Low        Key
	High       Key
	Stride     Key
}

type sliceRange struct {
	parent Path
	axes   []SliceAxis
	typ    ir.Type
}

// NewSliceRange returns a path slicing a slice given a parent path, slice axes, and result type.
func NewSliceRange(parent Path, axes []SliceAxis, typ ir.Type) Path {
	return &sliceRange{
		parent: parent,
		axes:   slices.Clone(axes),
		typ:    typ,
	}
}

func (p *sliceRange) Same(other Path) bool {
	otherT, ok := other.(*sliceRange)
	if !ok || len(p.axes) != len(otherT.axes) || !p.parent.Same(otherT.parent) {
		return false
	}
	for i, ax := range p.axes {
		otherAx := otherT.axes[i]
		if !sameKey(ax.Low, otherAx.Low) || !sameKey(ax.High, otherAx.High) || !sameKey(ax.Stride, otherAx.Stride) {
			return false
		}
	}
	return true
}

func (p *sliceRange) Expr() ir.Expr {
	parentExpr := p.parent.Expr()
	if _, isSlice := parentExpr.(*ir.SliceExpr); isSlice {
		parentExpr = &ir.ParenExpr{
			Src: &ast.ParenExpr{X: astExpr(parentExpr)},
			X:   parentExpr,
		}
	}
	curAST := astExpr(parentExpr)
	irAxes := make([]ir.SliceAxis, len(p.axes))
	var lastSrc *ast.SliceExpr
	for i, ax := range p.axes {
		src := &ast.SliceExpr{}
		if ax.Src != nil {
			*src = *ax.Src
		}
		src.X = curAST
		src.Low = astExpr(ax.LowExpr)
		src.High = astExpr(ax.HighExpr)
		src.Max = astExpr(ax.StrideExpr)
		src.Slice3 = ax.StrideExpr != nil || src.Slice3
		irAxes[i] = ir.SliceAxis{
			Src:    src,
			Low:    ax.LowExpr,
			High:   ax.HighExpr,
			Stride: ax.StrideExpr,
		}
		curAST = src
		lastSrc = src
	}
	return &ir.SliceExpr{
		Src:  lastSrc,
		X:    parentExpr,
		Axes: irAxes,
		Typ:  p.typ,
	}
}

func (p *sliceRange) Parent() Path                      { return p.parent }
func (*sliceRange) Store() ir.Storage                   { return nil }
func (p *sliceRange) SourceString(from *ir.File) string { return p.Expr().SourceString(from) }

// fieldRoot of the path.
type fieldRoot struct {
	field   *ir.Field
	storage ir.Storage
}

// NewRoot returns a new root path.
func NewRoot(field *ir.Field, storage ir.Storage) Path {
	return &fieldRoot{field: field, storage: storage}
}

func (p *fieldRoot) Same(other Path) bool {
	otherT, isRoot := other.(*fieldRoot)
	if !isRoot {
		return false
	}
	return p.field.Origin() == otherT.field.Origin()
}

func (p *fieldRoot) Expr() ir.Expr {
	return ir.NewIdent(p.storage)
}

func (*fieldRoot) Parent() Path {
	return nil
}

func (p *fieldRoot) Store() ir.Storage {
	return p.field.Storage()
}

func (p *fieldRoot) SourceString(from *ir.File) string {
	return p.field.Name.Name
}

type selectField struct {
	parent Path
	field  *ir.Field
}

// NewSelect returns a path from selecting a field given a parent.
func NewSelect(parent Path, field *ir.Field) Path {
	return &selectField{parent: parent, field: field}
}

func (p *selectField) Same(other Path) bool {
	otherT, isSelectField := other.(*selectField)
	if !isSelectField {
		return false
	}
	if p.field.Origin() != otherT.field.Origin() {
		return false
	}
	return p.parent.Same(otherT.parent)
}

func (p *selectField) Expr() ir.Expr {
	parentExpr := p.parent.Expr()
	return &ir.SelectorExpr{
		Src: &ast.SelectorExpr{
			X:   parentExpr.Expr(),
			Sel: p.field.Name,
		},
		X:    parentExpr,
		Stor: p.field.Storage(),
	}
}

func (p *selectField) Parent() Path {
	return p.parent
}

func (p *selectField) Store() ir.Storage {
	return p.field.Storage()
}

func (p *selectField) SourceString(from *ir.File) string {
	return fmt.Sprintf("%s.%s", p.parent.SourceString(from), p.field.Name.Name)
}

// varRoot of the path.
type varRoot struct {
	vr *ir.VarExpr
}

// NewVar returns a new root path.
func NewVar(vr *ir.VarExpr) Path {
	return &varRoot{vr: vr}
}

func (p *varRoot) Same(other Path) bool {
	otherT, isRoot := other.(*varRoot)
	if !isRoot {
		return false
	}
	return p.vr == otherT.vr
}

func (p *varRoot) Expr() ir.Expr {
	return ir.NewIdent(p.vr)
}

func (p *varRoot) Parent() Path {
	return nil
}

func (p *varRoot) Store() ir.Storage {
	return p.vr
}

func (p *varRoot) SourceString(from *ir.File) string {
	return p.vr.VName.Name
}

type localVar struct {
	s *ir.LocalVarStorage
}

// NewLocal is a path starting from a local variable.
func NewLocal(s *ir.LocalVarStorage) Path {
	return &localVar{s: s}
}

func (p *localVar) Same(other Path) bool {
	otherT, isRoot := other.(*localVar)
	if !isRoot {
		return false
	}
	return p.s == otherT.s
}

func (p *localVar) Expr() ir.Expr {
	return ir.NewIdent(p.s)
}

func (p *localVar) Store() ir.Storage {
	return p.s
}

func (p *localVar) Parent() Path {
	return nil
}

func (p *localVar) SourceString(from *ir.File) string {
	return p.s.NameDef().Name
}

// Proxy is a root path unknown at construction time.
type Proxy struct {
	x ir.Expr    // Will be set later.
	s ir.Storage // Will be set later.
}

// NewProxy is a path starting with an element that will only be known later
// (e.g. unrolling for loop: when a function returning field paths is unrolled, the variable used
// to start these field paths will be known only later)
func NewProxy() Path {
	return &Proxy{}
}

// Set an IR expression to represent the proxy.
func (p *Proxy) Set(x ir.Expr, s ir.Storage) {
	p.x = x
	p.s = s
}

// Same returns true if other is the same than the proxy.
func (p *Proxy) Same(other Path) bool {
	otherT, isProxy := other.(*Proxy)
	if !isProxy {
		return false
	}
	return p == otherT
}

// Parent of the proxy. Always returns nil.
func (p *Proxy) Parent() Path {
	return nil
}

// Expr returns the expression previously set.
func (p *Proxy) Expr() ir.Expr {
	return p.x
}

// Store returns the storage previously set.
func (p *Proxy) Store() ir.Storage {
	return p.s
}

// SourceString returns a string representing the path.
func (p *Proxy) SourceString(from *ir.File) string {
	if p.x == nil {
		return "<<<expression not set>>>"
	}
	return p.x.SourceString(from)
}

// Root of a given path.
func Root(path Path) Path {
	current := path
	for {
		up := current.Parent()
		if up == nil {
			return current
		}
		current = up
	}
}

// Split returns a slice of path from the root to the given path.
func Split(path Path) []Path {
	paths := []Path{path}
	for true {
		parent := paths[len(paths)-1].Parent()
		if parent == nil {
			break
		}
		paths = append(paths, parent)
	}
	slices.Reverse(paths)
	return paths
}
