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
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/options"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp"
)

// Build returns proxy values for the parameters of a function given the values of its
// generic parameters. The package options are used to evaluate the types of the parameters.
// No proxy is built for the receiver.
func Build(dev *api.Device, fn *ir.FuncDecl, genArgs []hostio.Value, options []options.PackageOption) ([]hostio.Value, error) {
	fe, err := grapheval.New(dev, fn.FullyQualifiedName(), options)
	if err != nil {
		return nil, err
	}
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
		if proxies[i], err = proxyFor(fitp, param); err != nil {
			return nil, errors.Errorf("cannot build a proxy for parameter %s of %s: %v", param.Name, fn.Name(), err)
		}
	}
	return proxies, nil
}

// proxyFor returns a surrogate with the concrete type of a parameter.
func proxyFor(ev *interp.Interpreter, param *ir.Field) (hostio.Value, error) {
	typ, err := concrete.Concrete(ev, param.Type())
	if err != nil {
		return nil, err
	}
	surrogate, err := surrogates.New(storepath.NewRoot(param, param.Storage()), typ)
	if err != nil {
		return nil, err
	}
	return cast.To[hostio.Value](surrogate)
}
