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

// Package uname provides unique names.
package uname

import (
	"fmt"
	"strconv"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	// Root generates unique numbered names given a common root.
	Root struct {
		unique       *Unique
		root         string
		alwaysSuffix bool

		nextSuffix int
	}

	// Name generated from a root.
	Name struct {
		root         *Root
		numberSuffix int
		uniqueSuffix int
	}
)

func newName(r *Root, numberSuffix int) Name {
	n := Name{
		root:         r,
		numberSuffix: numberSuffix,
	}
	s := n.String()
	for r.unique.Has(s) {
		n.uniqueSuffix = r.unique.nextUniqueSuffix(s)
		s = n.String()
	}
	return n
}

// Sub returns a new sub-root from this name.
func (n Name) Sub(suffix string) *Root {
	return n.root.unique.Root(n.String() + suffix)
}

// NameFor returns a numbered name given a new root.
func (n Name) NameFor(r *Root) Name {
	return newName(r, n.numberSuffix)
}

// String representation of the name.
func (n Name) String() string {
	uniqueSuffix := ""
	if n.uniqueSuffix > 0 {
		uniqueSuffix = "_" + strconv.Itoa(n.uniqueSuffix)
	}
	numberSuffix := ""
	if n.root.alwaysSuffix || n.numberSuffix > 0 {
		numberSuffix = strconv.Itoa(n.numberSuffix)
	}
	return fmt.Sprintf("%s%s%s", n.root.root, numberSuffix, uniqueSuffix)
}

// Next generates the next name.
func (r *Root) Next() Name {
	n := newName(r, r.nextSuffix)
	r.nextSuffix++
	return n
}

// Root returns the root as a string.
// Note that this may not be unique.
func (r *Root) Root() string {
	return r.root
}

// Unique generates unique names.
type Unique struct {
	done  map[string]int
	roots map[string]*Root
}

// New name generator.
func New() *Unique {
	return &Unique{
		done:  make(map[string]int),
		roots: make(map[string]*Root),
	}
}

func (n *Unique) newRoot(root string, alwaysSuffix bool) *Root {
	r := &Root{
		unique:       n,
		root:         root,
		alwaysSuffix: alwaysSuffix,
		nextSuffix:   0,
	}
	n.roots[root] = r
	return r
}

// Register a name as not available.
func (n *Unique) Register(name string) {
	n.done[name] = 1
}

// Root returns a name generator for a given root.
func (n *Unique) Root(root string) *Root {
	return n.newRoot(root, true)
}

// Name returns a unique name given a root.
func (n *Unique) Name(root string) (name string) {
	defer func() {
		n.Register(name)
	}()
	r, ok := n.roots[root]
	if !ok {
		r = n.newRoot(root, false)
	}
	return r.Next().String()
}

// Has reports whether s has already been registered.
func (n *Unique) Has(s string) bool {
	_, ok := n.done[s]
	return ok
}

func (n *Unique) nextUniqueSuffix(s string) int {
	next := n.done[s]
	n.done[s] = next + 1
	return next
}

// Ident returns an ident with a unique name.
func (n *Unique) Ident(id *ast.Ident) *ast.Ident {
	name := n.Name(id.Name)
	return &ast.Ident{Name: name}
}

// RegisterFieldNames register the names in the fields.
func (n *Unique) RegisterFieldNames(fields *ir.FieldList) {
	if fields == nil {
		return
	}
	for _, field := range fields.Fields() {
		if field.Name == nil {
			continue
		}
		n.Register(field.Name.Name)
	}
}

// RegisterImports registers the names under which a file references its imports.
func (n *Unique) RegisterImports(file *ir.File) {
	for _, imp := range file.Imports {
		if name := imp.Name(); ir.ValidName(name) {
			n.Register(name)
		}
	}
}

// RegisterDecls registers the names of package-level constants, types, functions, and variables.
func (n *Unique) RegisterDecls(decls *ir.Declarations) {
	for _, spec := range decls.Consts {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				n.Register(expr.VName.Name)
			}
		}
	}
	for _, tp := range decls.Types {
		if ir.ValidName(tp.Name()) {
			n.Register(tp.Name())
		}
	}
	for _, fn := range decls.Funcs {
		if ir.ValidName(fn.Name()) {
			n.Register(fn.Name())
		}
	}
	for _, spec := range decls.Vars {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				n.Register(expr.VName.Name)
			}
		}
	}
}

// Default returns a default value if a name is empty or equal to "_".
func Default(name, def string) string {
	if name == "" || name == "_" {
		return def
	}
	return name
}

// DefaultIdent returns a default value if the name in the ident is empty or equal to "_".
func DefaultIdent(id *ast.Ident, def string) *ast.Ident {
	return &ast.Ident{Name: Default(id.Name, def)}
}
