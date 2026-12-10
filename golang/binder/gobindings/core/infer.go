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

package core

import (
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir/generics"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

// inferFetcher evaluates IR expressions at compile time to infer the values of generic parameters.
type inferFetcher struct {
	*interp.Interpreter
	errs *fmterr.Appender
}

// Sub returns a fetcher with additional values defined in its context.
func (f *inferFetcher) Sub(file *ir.File, vals map[string]ir.Element) (ir.Evaluator, error) {
	fitp, err := f.SubInterp(file, vals)
	return &inferFetcher{Interpreter: fitp, errs: f.errs}, err
}

// Err returns the accumulator of errors.
func (f *inferFetcher) Err() *fmterr.Appender {
	return f.errs
}

// paramName returns the name of a parameter or an empty string if the parameter has no name.
func paramName(param *ir.Field) string {
	if param.Name == nil {
		return ""
	}
	return param.Name.Name
}

// argExprs returns IR expressions typed with the types of the values of the arguments.
// Only the types of the arguments are used to infer the values of generic parameters.
func argExprs(params []*ir.Field, args []hostio.Value) ([]ir.Expr, error) {
	exprs := make([]ir.Expr, len(args))
	for i, arg := range args {
		param := params[i]
		if arg == nil || arg.Type() == nil {
			return nil, hostio.InputTypeError(paramName(param), param.Type(), arg)
		}
		name := param.Name
		if name == nil {
			name = &ast.Ident{Name: "_"}
		}
		exprs[i] = ir.NewIdent(&ir.LocalVarStorage{Src: name, Typ: arg.Type()})
	}
	return exprs, nil
}

// evalGenValue evaluates at compile time the value inferred for a generic parameter.
func evalGenValue(fetcher *inferFetcher, value ir.GenericValue) (hostio.Value, error) {
	el, err := fetcher.EvalExpr(value.Value())
	if err != nil {
		return nil, errors.Errorf("cannot evaluate the value %s inferred for generic parameter %s: %v", value.Value().SourceString(fetcher.File()), value.Name(), err)
	}
	val, err := cast.To[hostio.Value](ir.BareValue(el))
	if err != nil {
		return nil, errors.Errorf("cannot use the value %s inferred for generic parameter %s: %v", value.Value().SourceString(fetcher.File()), value.Name(), err)
	}
	return val, nil
}

// evalGenValues evaluates the values inferred for the generic parameters from position first onwards.
// An error is returned if the value of one of these generic parameters has not been inferred.
func (c coreFunc) evalGenValues(fetcher *inferFetcher, values []ir.GenericValue, first int) ([]hostio.Value, error) {
	genParams := c.fn.FuncType().GenParams.Fields.Fields()
	var missing []string
	genVals := make([]hostio.Value, 0, len(genParams)-first)
	for i := first; i < len(genParams); i++ {
		if i >= len(values) || values[i] == nil {
			missing = append(missing, genParams[i].Name.Name)
			continue
		}
		val, err := evalGenValue(fetcher, values[i])
		if err != nil {
			return nil, err
		}
		genVals = append(genVals, val)
	}
	if len(missing) > 0 {
		return nil, errors.Errorf("cannot infer generic parameter(s) %s of %s from the arguments", strings.Join(missing, ", "), c.fn.Name())
	}
	return genVals, nil
}

// infer returns the values of the generic parameters of the function inferred from the values of its arguments.
// Only the values of the remaining generic parameters are returned,
// as elements evaluated at compile time.
func (c coreFunc) infer(fe *grapheval.FuncEval, genArgs, args []hostio.Value) ([]hostio.Value, error) {
	fType := c.fn.FuncType()
	params := fType.Params.Fields()
	if len(args) != len(params) {
		return nil, errors.Errorf("cannot infer the generic parameters of %s: got %d argument(s) but want %d", c.fn.Name(), len(args), len(params))
	}
	exprs, err := argExprs(params, args)
	if err != nil {
		return nil, err
	}
	fitp, err := fe.Interpreter().ForFile(c.fn.File())
	if err != nil {
		return nil, err
	}
	errs := &fmterr.Errors{}
	fetcher := &inferFetcher{
		Interpreter: fitp,
		errs:        errs.NewAppender(fitp.File().FileSet()),
	}
	// All generic parameters, including the ones already set, are inferred from the original
	// function signature: the axes of the parameter types are then all unified with the arguments.
	inferred, ok := generics.Infer(fetcher, ir.NewFuncValExpr(ir.NewIdent(c.fn), c.fn), exprs)
	if !ok {
		if err := errs.ToError(); err != nil {
			return nil, fmt.Errorf("cannot infer the generic parameters of %s: %w", c.fn.Name(), err)
		}
		return nil, errors.Errorf("cannot infer the generic parameters of %s", c.fn.Name())
	}
	genVals, err := c.evalGenValues(fetcher, inferred.FuncType().GenParams.Values, len(genArgs))
	if err != nil {
		return nil, err
	}
	return genVals, nil
}
