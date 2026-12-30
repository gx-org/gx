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

// Package proxies builds proxy values for the parameters of a generic function.
//
// A proxy value is an element with the concrete type and shape of an argument.
// Proxy values are used to compile a generic function once the values of its generic
// parameters are known but before the values of its parameters are.
package proxies

import (
	"github.com/pkg/errors"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
)

// ErrSliceParameter is returned by Build when a parameter type contains a slice.
var ErrSliceParameter = errors.New("slice parameter requires concrete argument")

// Build returns proxy values for the parameters of a function given the values of its
// generic parameters. The function evaluator is used to evaluate the types of the parameters.
// No proxy is built for the receiver.
func Build(fe *grapheval.FuncEval, fn *ir.FuncDecl, genArgs []hostio.Value) ([]hostio.Value, error) {
	fitp, err := fe.Interpreter().ForFile(fn.File())
	if err != nil {
		return nil, err
	}
	params := fn.FuncType().Params.Fields()
	if len(params) == 0 {
		return nil, nil
	}
	// Define the generic parameters in the frame of the function
	// so that the types of the parameters can be evaluated.
	frame, err := fitp.Context().PushFuncFrame(fn)
	if err != nil {
		return nil, err
	}
	defer fitp.Context().PopFrame()
	genParams := fn.FuncType().GenParams.Fields.Fields()
	if len(genArgs) != len(genParams) {
		return nil, errors.Errorf("%s has %d generic parameters but %d values were given", fn.Name(), len(genParams), len(genArgs))
	}
	conv := fe.InputConverter(fn)
	for i, genParam := range genParams {
		if err := hostio.CheckType(genParam, genArgs[i]); err != nil {
			return nil, err
		}
		el, err := conv.ElementFromArgValue(fitp, genParam, i, genArgs[i])
		if err != nil {
			return nil, err
		}
		frame.Define(genParam.Name, engine.Copy(el))
	}
	proxies := make([]hostio.Value, len(params))
	for i, param := range params {
		typ, err := concrete.Concrete(fitp, param.Type())
		if err != nil {
			return nil, errors.Errorf("cannot build a proxy for parameter %s of %s: %v", param.Name, fn.Name(), err)
		}
		hasSlice, err := hasSliceType(typ)
		if err != nil {
			return nil, errors.Errorf("cannot build a proxy for parameter %s of %s: %v", param.Name, fn.Name(), err)
		}
		if hasSlice {
			return nil, errors.Wrapf(ErrSliceParameter, "cannot build a proxy for parameter %s of %s", param.Name, fn.Name())
		}
		if proxies[i], err = proxyFor(param, typ); err != nil {
			return nil, errors.Errorf("cannot build a proxy for parameter %s of %s: %v", param.Name, fn.Name(), err)
		}
	}
	return proxies, nil
}

func hasSliceType(typ ir.Type) (bool, error) {
	seen := map[*ir.NamedType]bool{}
	var check func(ir.Type) (bool, error)
	check = func(t ir.Type) (bool, error) {
		switch t := t.(type) {
		case *ir.SliceType:
			return true, nil
		case *ir.NamedType:
			if seen[t] {
				return false, nil
			}
			seen[t] = true
			if t.Underlying == nil {
				return false, errors.Errorf("named type %s has no underlying type", t.ReferString(nil))
			}
			return check(t.Underlying.Val())
		case *ir.StructType:
			for _, field := range t.Fields.Fields() {
				if ok, err := check(field.Type()); err != nil || ok {
					return ok, err
				}
			}
		}
		return false, nil
	}
	return check(typ)
}

// proxyFor returns a surrogate with the concrete type of a parameter.
func proxyFor(param *ir.Field, typ ir.Type) (hostio.Value, error) {
	surrogate, err := surrogates.New(storepath.NewRoot(param, param.Storage()), typ)
	if err != nil {
		return nil, err
	}
	return cast.To[hostio.Value](surrogate)
}
