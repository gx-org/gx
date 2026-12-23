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

package compeval

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
)

type runner struct{}

var rn = runner{}

// Runner returns a function runner running compeval and keyword functions.
// Other (non-compeval) functions are not being executed but use the proxy runner instead.
func Runner() engine.Runners {
	return rn
}

// FuncDecl runs a function implemented in GX.
func (runner) FuncDecl(fDecl *ir.FuncDecl, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	if fDecl.FuncType().Nature.CompEval {
		return interp.Runners().FuncDecl(fDecl, env, call, fType, recv, genArgs, args)
	}
	return surrogates.Call(call, fType)
}

// FuncLit runs a function literal.
func (runner) FuncLit(lit *ir.FuncLit, env *engine.Env, ctx *context.Context, call *ir.FuncCallExpr, fType *ir.FuncType, args []ir.Element) ([]ir.Element, error) {
	return surrogates.Call(call, fType)
}

// Keyword runs a keyword in GX.
func (runner) Keyword(fn *ir.FuncKeyword, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return interp.Runners().Keyword(fn, env, call, fType, recv, genArgs, args)
}

// Builtin runs a function builtin in GX or provided by a backend.
func (runner) Builtin(fn *ir.FuncBuiltin, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	fnType := fn.FuncType()
	if fnType != nil && fnType.Nature.CompEval {
		return interp.Runners().Builtin(fn, env, call, fType, recv, genArgs, args)
	}
	return surrogates.Call(call, fType)
}

// IMethod returns a surrogate result for an interface method call at compile time.
func (runner) IMethod(_ *ir.IMethod, _ *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, _ engine.Copier, _, _ []ir.Element) ([]ir.Element, error) {
	return surrogates.Call(call, fType)
}
