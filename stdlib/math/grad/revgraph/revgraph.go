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

// Package revgraph computes a reverse graph from IR expressions.
package revgraph

import (
	"go/token"
	"path"
	"strconv"
	"strings"

	"github.com/gx-org/gx/base/uname"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/src/gx/format"
	"github.com/gx-org/gx/stdlib/math/grad/gradann"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

var traceAll = false

type (
	nodeID int

	node[T ir.Node] struct {
		graph       *Graph
		fetcher     ir.Fetcher
		id          nodeID
		irnode      T
		activeCache leafCache
	}
)

func newNode[T ir.Node](p *processor, isrc T) node[T] {
	n := newNodeNoID[T](p, isrc)
	n.id = nodeID(p.Graph.nextID)
	p.Graph.nextID++
	return n
}

func newNodeNoID[T ir.Node](proc *processor, isrc T) node[T] {
	return node[T]{graph: proc.Graph, fetcher: proc.fetcher, irnode: isrc, id: -1}
}

func (n *node[T]) source() ast.Node {
	return n.irnode.Node()
}

func (n *node[T]) err() *fmterr.Appender {
	return n.fetcher.Err()
}

func (n *node[T]) file() *ir.File {
	return n.fetcher.File()
}

func (n *node[T]) String() string {
	var s strings.Builder
	if err := format.Node(&s, token.NewFileSet(), n.irnode.Node()); err != nil {
		s.WriteString(err.Error())
	}
	return s.String()
}

// Graph representing the compute done in a root block.
type Graph struct {
	macro  *elements.MacroCall
	fn     ir.Func
	unames *uname.Unique
	root   stmt
	nextID int

	wrts           wrt.WRTs
	leafRoot       *leafNode
	nResults       *namedFields
	nParams        *namedFields
	typeParamsExpr []ast.Expr

	pkgIdents    map[string]string
	extraImports []*ast.ImportSpec
}

// New reverse graph.
func New(macro *elements.MacroCall, fn ir.Func) (*Graph, error) {
	g := &Graph{
		macro:  macro,
		unames: uname.New(),
		fn:     fn,
	}
	fType := g.fn.FuncType()
	// Register all names to avoid duplicates.
	nameFields(g.unames, "recv", fType.Receiver)
	g.nParams = nameFields(g.unames, "par", fType.Params)
	g.unames.RegisterFieldNames(fType.GenParams.Fields)
	file := g.fn.File()
	for _, imp := range file.Imports {
		g.unames.Register(imp.Name())
	}
	for _, spec := range file.Package.Decls.Consts {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				g.unames.Register(expr.VName.Name)
			}
		}
	}
	for _, tp := range file.Package.Decls.Types {
		if ir.ValidName(tp.Name()) {
			g.unames.Register(tp.Name())
		}
	}
	for _, fn := range file.Package.Decls.Funcs {
		if ir.ValidName(fn.Name()) {
			g.unames.Register(fn.Name())
		}
	}
	for _, spec := range file.Package.Decls.Vars {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				g.unames.Register(expr.VName.Name)
			}
		}
	}
	g.nResults = nameFields(g.unames, "res", fType.Results)
	// Build the VJP params and function signatures.
	var err error
	g.wrts, err = wrt.Build(fType, g.nResults.fields)
	if err != nil {
		return nil, err
	}
	g.leafRoot = buildLeafTree(fType, g.wrts)
	return g, nil
}

func concatFieldList(lists ...*ast.FieldList) *ast.FieldList {
	all := ast.FieldList{}
	for _, list := range lists {
		all.List = append(all.List, list.List...)
	}
	return &all
}

// BuildType builds the type of the function.
func (g *Graph) BuildType() *ast.FuncType {
	fType := g.fn.FuncType()
	vjpFuncs := make([]*ast.Field, len(g.wrts))
	for i, gradParam := range g.wrts {
		vjpFuncs[i] = &ast.Field{
			Type: gradParam.FuncType(),
		}
	}
	vjpType := &ast.FuncType{
		// Same as the original function.
		TypeParams: fType.Src.TypeParams,
		// Same parameters (but named) as the original function.
		Params: g.nParams.fields,
		// Return the result of the original function as well as
		// a backward function to compute the gradient.
		Results: concatFieldList(
			fType.Src.Results,
			&ast.FieldList{List: vjpFuncs},
		),
	}
	return vjpType
}

// VJPs returns all the parameters with which the gradient is going to be computed with respect to.
func (g *Graph) VJPs() []wrt.WRT {
	return g.wrts
}

// Func returns the function represented by the graph.
func (g *Graph) Func() ir.Func {
	return g.fn
}

// ExtraImports returns synthetic imports required to compile the VJP body.
func (g *Graph) ExtraImports() []*ast.ImportSpec {
	return g.extraImports
}

// EnsureImport returns an unshadowed package identifier for pkgPath, or "" when
// pkgPath is the current package, recording a synthetic import on demand if
// the file does not already import pkgPath under an unshadowed name.
func (g *Graph) EnsureImport(pkgPath string) string {
	if ident, ok := g.pkgIdents[pkgPath]; ok {
		return ident
	}
	if g.pkgIdents == nil {
		g.pkgIdents = make(map[string]string)
	}
	file := g.fn.File()
	if file.Package.Path() == pkgPath {
		// NOMUTANTS(SBR): Memoization only; repeat calls yield "".
		g.pkgIdents[pkgPath] = ""
		return ""
	}
	if imp := file.FindImport(pkgPath); imp != nil {
		if name := imp.Name(); name != "_" && name != "." && !isShadowedBySignature(g.fn.FuncType(), name) {
			// NOMUTANTS(SBR): Memoization only; repeat calls yield name.
			g.pkgIdents[pkgPath] = name
			return name
		}
	}
	baseName := path.Base(pkgPath)
	alias := g.unames.Name(baseName)
	g.pkgIdents[pkgPath] = alias
	var nameIdent *ast.Ident
	if alias != baseName {
		nameIdent = &ast.Ident{Name: alias}
	}
	g.extraImports = append(g.extraImports, &ast.ImportSpec{
		Name: nameIdent,
		Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(pkgPath)},
	})
	return alias
}

func isShadowedBySignature(fType *ir.FuncType, name string) bool {
	for _, list := range []*ir.FieldList{fType.Receiver, fType.Params, fType.GenParams.Fields, fType.Results} {
		for _, f := range list.Fields() {
			if f.Name != nil && f.Name.Name == name {
				return true
			}
		}
	}
	return false
}

type processor struct {
	*Graph
	fetcher ir.Fetcher
}

// Process a block statement to build its corresponding graph.
func (g *Graph) Process(fetcher ir.Fetcher) (*ast.BlockStmt, bool) {
	p := &processor{Graph: g, fetcher: fetcher}
	var root stmt
	var ok bool
	if ann := gradann.Get(g.fn); ann != nil {
		root, ok = p.processFuncWithAnn(ann)
	} else {
		root, ok = p.processFuncWithoutAnn()
	}
	if !ok {
		return nil, false
	}
	astmts := g.newASTOut(fetcher)
	if ok := root.build(astmts); !ok {
		return nil, false
	}
	return &ast.BlockStmt{List: astmts.stmts}, true
}

func (p *processor) processFuncWithoutAnn() (stmt, bool) {
	fnWithBody, ok := p.fn.(*ir.FuncDecl)
	if !ok {
		return nil, p.fetcher.Err().Appendf(p.fn.Node(), "function %s requires a gradient specification", p.fn.ReferString(p.fetcher.File()))
	}
	root, ok := p.processBlockStmt(fnWithBody.Body)
	typeParams := p.fn.FuncType().GenParams.Fields.Fields()
	if len(typeParams) == 0 {
		return root, ok
	}
	p.typeParamsExpr = make([]ast.Expr, len(typeParams))
	for i, typeParam := range typeParams {
		p.typeParamsExpr[i] = &ast.Ident{Name: typeParam.Name.Name}
	}
	return root, ok
}
