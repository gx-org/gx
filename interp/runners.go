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

package interp

import (
	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
)

// runners provide runners to the environment to execute functions.
type runners struct{}

var run = runners{}

// Runners returns a set of runners to run all functions.
func Runners() engine.Runners {
	return run
}

func (runners) FuncDecl(fn *ir.FuncDecl, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	if fn.Body == nil {
		return nil, fmterr.Errorf(fn.File().FileSet(), fn.Node(), "missing function body")
	}
	fitp := newInterp(env.Registry(), env.Context(), env.Engine())
	if len(genArgs) == 0 && recv != nil {
		if named, ok := recv.Type().(*ir.NamedType); ok && len(named.GenParams.Values) > 0 {
			var err error
			if genArgs, err = evalGenericValues(fitp, named.GenParams.Values); err != nil {
				return nil, err
			}
		}
	}
	// Create a new function frame.
	funcFrame, err := env.Context().PushFuncFrame(fn)
	if err != nil {
		return nil, err
	}
	defer env.Context().PopFrame()
	ftype := fn.FuncType()
	results := ftype.Results
	if results != nil {
		for _, resultName := range fieldNames(results.List) {
			funcFrame.Define(resultName, nil)
		}
	}
	// Add the receiver name to the function frame if present.
	if recv != nil {
		recvField := fn.FuncType().ReceiverField()
		if recvField != nil && ir.ValidIdent(recvField.Name) {
			recv = recv.Copy()
			funcFrame.Define(recvField.Name, recv)
		}
	}
	assignTypeParameters(ftype, funcFrame, genArgs)
	if err := assignArgumentValues(ftype, funcFrame, args); err != nil {
		return nil, err
	}
	// Evaluate the function within the frame.
	return evalFuncBody(fitp, fn.Body)
}

// Builtin runs a function provided by a backend.
func (r runners) Builtin(fn *ir.FuncBuiltin, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return r.call(fn, fn.Impl, env, call, fType, recv, genArgs, args)
}

// Keyword runs a keyword in GX.
func (r runners) Keyword(fn *ir.FuncKeyword, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) ([]ir.Element, error) {
	return r.call(fn, fn.Impl, env, call, fType, recv, genArgs, args)
}

// IMethod cannot be invoked directly at runtime without a concrete receiver.
func (runners) IMethod(meth *ir.IMethod, env *engine.Env, _ *ir.FuncCallExpr, _ *ir.FuncType, _ engine.Copier, _, _ []ir.Element) ([]ir.Element, error) {
	return nil, fmterr.InternalAt(env.File().FileSet(), meth.Node(), "cannot call interface method %s without a concrete receiver", meth.Name())
}

func (runners) call(fn ir.Func, impl ir.FuncImpl, env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv engine.Copier, genArgs, args []ir.Element) (_ []ir.Element, err error) {
	defer func() {
		if err == nil || undef.Is(err) {
			return
		}
		if _, isCompErr := err.(*ir.CompileError); isCompErr {
			return
		}
		err = fmterr.Error(env.File().FileSet(), call.Expr(), err)
	}()
	if impl == nil {
		return nil, errors.Errorf("function %s has no implementation", fn.ReferString(env.File()))
	}
	builtin, isBuiltin := impl.Implementation().(elements.FuncBuiltin)
	if !isBuiltin {
		return nil, errors.Errorf("type %T is not a function builtin implementation", impl)
	}
	if builtin == nil {
		return nil, errors.Errorf("function %s has no implementation", fn.ReferString(env.File()))
	}
	return builtin(env, call, fType, recv, genArgs, args)
}
