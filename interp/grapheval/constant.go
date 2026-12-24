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

package grapheval

import (
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
)

// constant is a GX value represented as a node in the graph.
type constant struct {
	*elements.ConstantNode[*BackendNode]
}

var (
	_ cmp.Canonical                   = (*constant)(nil)
	_ engine.ConstantElement          = (*constant)(nil)
	_ engine.Element                  = (*constant)(nil)
	_ elements.ArraySlicer            = (*constant)(nil)
	_ engine.Slicer                   = (*constant)(nil)
	_ materialise.ElementMaterialiser = (*constant)(nil)
	_ materialise.Node                = (*constant)(nil)
	_ engine.Copier                   = (*constant)(nil)
	_ engine.WithAxes                 = (*constant)(nil)
	_ ir.WithLength                   = (*constant)(nil)
	_ togo.CompileValue               = (*constant)(nil)
	_ flatten.Unflattener             = (*constant)(nil)
)

func newConstant(ctx ir.Evaluator, ev *Ops, cst engine.Constant) (*constant, error) {
	base, err := elements.NewConstantNode(ctx, ev, cst, func(val compute.Value, typ ir.Type) (*BackendNode, error) {
		return NewBackendNode(ev, typ, val)
	})
	if err != nil {
		return nil, err
	}
	return &constant{ConstantNode: base}, nil
}

// Unflatten creates a GX value from the next handles available in the parser.
func (n *constant) Unflatten(handles *flatten.Parser) (ir.Element, error) {
	return n.Node().Unflatten(handles)
}

// Copy the graph node by returning itself.
func (n *constant) Copy() engine.Copier {
	return n
}

// GoValue of the underlying element.
func (n *constant) GoValue() (any, error) {
	return togo.CpValue(n.Constant())
}

// Materialise materialises the constant on mat.Graph(), creating a new constant
// node when materialising into a different graph.
func (n *constant) Materialise(mat materialise.Materialiser) (materialise.Node, error) {
	if mat.Graph() == n.Engine().Graph() {
		return n, nil
	}
	ops, err := cast.To[*Ops](mat)
	if err != nil {
		return nil, err
	}
	return newConstant(nil, ops, n.Constant())
}
