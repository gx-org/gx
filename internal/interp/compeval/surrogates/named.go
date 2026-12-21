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

package surrogates

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type named struct {
	path  storepath.Path
	ntype *elements.NamedType
}

var (
	_ engine.NamedType = (*named)(nil)
	_ cmp.Canonical    = (*named)(nil)
	_ ir.WithStore     = (*named)(nil)
)

var emptyStruct = &ir.StructType{
	Fields: &ir.FieldList{},
}

func newInterface(path storepath.Path, typ ir.TypeMethods) (Element, error) {
	under, err := newStruct(path, emptyStruct)
	return &named{
		path:  path,
		ntype: elements.NewNamedType(typ, under),
	}, err
}

func newNamedType(path storepath.Path, typ *ir.NamedType) (Element, error) {
	under, err := New(path, typ.Underlying.Val())
	if err != nil {
		return nil, err
	}
	return &named{
		path:  path,
		ntype: elements.NewNamedType(typ, under),
	}, nil
}

func (n *named) Store() ir.Storage {
	return n.path.Store()
}

func (n *named) Under() (ir.Element, error) {
	return n.ntype.Under()
}

func (n *named) Select(env *engine.Env, expr *ir.SelectorExpr) (ir.Element, error) {
	return n.ntype.Select(env, expr)
}

func (n *named) Copy() engine.Copier {
	return n
}

func (n *named) Expr(ir.Evaluator, ast.Expr) ([]ir.Expr, error) {
	return []ir.Expr{n.path.Expr()}, nil
}

func (n *named) AlgExpr(evaluator ir.Evaluator) (cmp.Expr, error) {
	return n.ntype.AlgExpr(evaluator)
}

func (n *named) SourceString(from *ir.File) string {
	return n.path.SourceString(from)
}

func (n *named) Type() ir.Type {
	return n.ntype.Type()
}
