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

package control

import (
	"fmt"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builtins"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/builtin"
)

type while struct {
	builtin.Func
}

func (f while) BuildFuncIR(pkg *ir.Package) (*ir.FuncBuiltin, error) {
	return builtin.IRFuncBuiltin[while]("While", evalWhile, pkg), nil
}

// Described in Go syntax, control.While has the signature:
//
//	func While[T any](state T, cond func(state T) bool, body func(state T) T) T
//
// The `cond` and `body` functions must accept the iteration state through identical parameters, and
// the body function must return a new iteration state. Last, the overall While() function takes an
// initial iteration state and returns the final state.
func (f while) BuildFuncType(tpcmp ir.TypeEval, call *ir.FuncCallExpr) (*ir.FuncType, error) {
	stateType := call.Args[0].Type()
	condType := &ir.FuncType{ // `func(state T) bool`
		BaseType: ir.BaseType[*ast.FuncType]{Src: &ast.FuncType{Func: call.Node().Pos()}},
		Params:   builtins.Fields(call, stateType),
		Results:  builtins.Fields(call, ir.BoolType()),
	}
	bodyType := &ir.FuncType{ // `func(state T) T`
		BaseType: ir.BaseType[*ast.FuncType]{Src: &ast.FuncType{Func: call.Node().Pos()}},
		Params:   builtins.Fields(call, stateType),
		Results:  builtins.Fields(call, stateType),
	}
	return &ir.FuncType{
		BaseType: ir.BaseType[*ast.FuncType]{Src: &ast.FuncType{Func: call.Node().Pos()}},
		Params:   builtins.Fields(call, stateType, condType, bodyType),
		Results:  builtins.Fields(call, stateType),
	}, nil
}

type toHostArrayer interface {
	ToHostArray() (*hostio.HostArray, error)
}

func evalWhile(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	if _, ok := env.Engine().(*eagereval.Ops); ok {
		return evalWhileHost(env, call, args)
	}
	ev, err := cast.To[*grapheval.Ops](env.Engine())
	if err != nil {
		return nil, err
	}
	return evalWhileGraph(env, ev, call, args)
}

func evalWhileGraph(env *engine.Env, ev *grapheval.Ops, call *ir.FuncCallExpr, args []ir.Element) ([]ir.Element, error) {
	g := ev.Graph()
	cond, _, err := grapheval.GraphFromElement(env, call, args[1], args[:1])
	if err != nil {
		return nil, err
	}
	body, _, err := grapheval.GraphFromElement(env, call, args[2], args[:1])
	if err != nil {
		return nil, err
	}

	stateNodes, _, err := materialise.Flatten(builtin.Materialiser(env), args[0])
	if err != nil {
		return nil, err
	}

	fnState, err := g.While(cond, body, stateNodes...)
	if err != nil {
		return nil, err
	}
	return ev.ElementsFromTuple(fnState, args[:1])
}

func evalWhileHost(env *engine.Env, call *ir.FuncCallExpr, args []ir.Element) ([]ir.Element, error) {
	condFn, err := coreiface.Cast[engine.Func](args[1])
	if err != nil {
		return nil, fmt.Errorf("control.While condition: %w", err)
	}
	bodyFn, err := coreiface.Cast[engine.Func](args[2])
	if err != nil {
		return nil, fmt.Errorf("control.While body: %w", err)
	}

	state := args[0]
	for {
		condType, err := cast.To[*ir.FuncType](condFn.Type())
		if err != nil {
			return nil, err
		}
		condOuts, err := condFn.Call(env, call, condType, nil, []ir.Element{state})
		if err != nil {
			return nil, err
		}
		if len(condOuts) != 1 {
			return nil, fmt.Errorf("control.While condition returned %d values, want 1", len(condOuts))
		}
		keepGoing, err := evalWhileCond(env, condOuts[0])
		if err != nil {
			return nil, err
		}
		if !keepGoing {
			return []ir.Element{state}, nil
		}
		bodyType, err := cast.To[*ir.FuncType](bodyFn.Type())
		if err != nil {
			return nil, err
		}
		bodyOuts, err := bodyFn.Call(env, call, bodyType, nil, []ir.Element{state})
		if err != nil {
			return nil, err
		}
		if len(bodyOuts) != 1 {
			return nil, fmt.Errorf("control.While body returned %d values, want 1", len(bodyOuts))
		}
		state = bodyOuts[0]
	}
}

func evalWhileCond(env *engine.Env, el ir.Element) (bool, error) {
	coreEl, err := coreiface.ToCore(el)
	if err != nil {
		return false, err
	}
	if _, ok := coreEl.(engine.ConstantElement); ok {
		return env.Engine().EvalCond(env.ExprEval(), el)
	}
	hostVal, err := cast.To[toHostArrayer](coreEl)
	if err != nil {
		return false, fmt.Errorf("cannot evaluate control.While condition on the host: %w", err)
	}
	arr, err := hostVal.ToHostArray()
	if err != nil {
		return false, fmt.Errorf("cannot evaluate control.While condition on the host: %w", err)
	}
	val, err := hostio.ToAtom[bool](arr)
	if err != nil {
		return false, fmt.Errorf("cannot evaluate control.While condition on the host: %w", err)
	}
	return val, nil
}
