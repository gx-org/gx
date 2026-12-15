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

package interp

import (
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

// CapturedValue pairs a captured variable identifier with a bound element.
type CapturedValue struct {
	Ident *ast.Ident
	Value ir.Element
}

// FuncLit is an interpreted function literal with an enclosing captured scope.
type FuncLit interface {
	engine.Func
	// Lit returns the underlying IR function literal.
	Lit() *ir.FuncLit
	// CapturedValue returns the element bound to id in the function literal's captured scope.
	CapturedValue(id *ast.Ident) (ir.Element, error)
	// CallWithCaptures evaluates the function literal in a cloned context with
	// captured variables bound to captures.
	CallWithCaptures(env *engine.Env, args []ir.Element, captures []CapturedValue) ([]ir.Element, error)
}

// funcLit is a function represented as a subgraph.
type funcLit struct {
	lit   *ir.FuncLit
	fType *ir.FuncType
	ctx   *context.Context
}

var (
	_ FuncLit             = (*funcLit)(nil)
	_ flatten.Unflattener = (*funcLit)(nil)
)

// NewFuncLit creates a new function literal.
func NewFuncLit(lit *ir.FuncLit, fType *ir.FuncType, ctx *context.Context) engine.Func {
	return &funcLit{
		lit:   lit,
		fType: fType,
		ctx:   ctx.FuncLitFrame(lit),
	}
}

// FuncIR returns the IR function represented by the graph.
func (sg *funcLit) FuncIR() ir.Func {
	return sg.lit
}

// Recv returns the receiver of the function.
func (sg *funcLit) Recv() *engine.Receiver {
	return nil
}

// Call the function literal given its set of arguments,
// effectively inlining the function in the parent graph.
func (sg *funcLit) Call(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, genArgs, args []ir.Element) ([]ir.Element, error) {
	return env.Runners().FuncLit(sg.lit, env, sg.ctx, call, fType, args)
}

// Lit returns the underlying IR function literal.
func (sg *funcLit) Lit() *ir.FuncLit {
	return sg.lit
}

// CapturedValue returns the element bound to id in the function literal's captured scope.
func (sg *funcLit) CapturedValue(id *ast.Ident) (ir.Element, error) {
	return sg.ctx.CurrentFrame().Find(id)
}

// CallWithCaptures evaluates the function literal in a fresh cloned context with
// captured variables bound to captures.
func (sg *funcLit) CallWithCaptures(env *engine.Env, args []ir.Element, captures []CapturedValue) ([]ir.Element, error) {
	ctx := sg.ctx.Clone()
	frame := ctx.CurrentFrame()
	for _, capVal := range captures {
		frame.Define(capVal.Ident, engine.Copy(capVal.Value))
	}
	return env.Runners().FuncLit(sg.lit, env, ctx, nil, sg.fType, args)
}

// FuncLit runs a function literal.
func (runners) FuncLit(lit *ir.FuncLit, env *engine.Env, ctx *context.Context, call *ir.FuncCallExpr, _ *ir.FuncType, args []ir.Element) ([]ir.Element, error) {
	funcFrame := ctx.PushBlockFrame()
	defer ctx.PopFrame()
	fType := lit.FuncType()
	if err := assignArgumentValues(fType, funcFrame, args); err != nil {
		return nil, err
	}
	if fType.Results != nil {
		for _, resultName := range fieldNames(fType.Results.List) {
			funcFrame.Define(resultName, nil)
		}
	}
	fitp := newInterp(env.Registry(), ctx, env.Engine())
	return evalFuncBody(fitp, lit.Body)
}

// Unflatten creates a GX value from the next handles available in the parser.
func (sg *funcLit) Unflatten(handles *flatten.Parser) (ir.Element, error) {
	return elements.NewIRNode(sg.lit), nil
}

// Type of the function.
func (sg *funcLit) Type() ir.Type {
	return sg.fType
}
