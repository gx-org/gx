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
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp/engine"
)

type runner struct{}

var rn = runner{}

// Runner returns a function runner only building runtime values for results.
// No function is being executed.
func Runner() engine.Runners {
	return rn
}

// FuncDecl runs a function implemented in GX.
func (runner) FuncDecl(fDecl *ir.FuncDecl, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return Call(call, fType)
}

// FuncLit runs a function literal.
func (runner) FuncLit(lit *ir.FuncLit, env *engine.Env, ctx *context.Context, call *ir.FuncCallExpr, fType *ir.FuncType, args []ir.Element) ([]ir.Element, error) {
	return Call(call, fType)
}

// Builtin runs a function provided by a backend.
func (runner) Builtin(fn *ir.FuncBuiltin, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return Call(call, fType)
}

// Keyword runs a keyword in GX.
func (runner) Keyword(fn *ir.FuncKeyword, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return Call(call, fType)
}

// IMethod returns a surrogate result for an interface method call.
func (runner) IMethod(_ *ir.IMethod, _ *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, _ engine.Copier, _, _ []ir.Element) ([]ir.Element, error) {
	return Call(call, fType)
}

// CallFrom returns surrogate values for all results of a function simulating a function call.
// Root is used as the parent of the surrogate values returned in the result.
func CallFrom(root storepath.Path, fType *ir.FuncType) ([]ir.Element, error) {
	res := fType.Results.Fields()
	els := make([]ir.Element, len(res))
	for i, ri := range res {
		var err error
		els[i], err = New(root, ri.Type())
		if err != nil {
			return nil, err
		}
	}
	return els, nil
}

// Call returns surrogate values for all results of a function simulating a function call.
func Call(call *ir.FuncCallExpr, fType *ir.FuncType) ([]ir.Element, error) {
	return CallFrom(storepath.NewUniqueIR(call), fType)
}
