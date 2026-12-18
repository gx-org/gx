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
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir/generics"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

// inferFetcher evaluates IR expressions at compile time to infer or specialise
// the generic parameters of a function.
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

// errorf returns an error with a formatted message wrapping the errors appended to the fetcher.
// An internal error is returned if no error has been appended.
func (f *inferFetcher) errorf(format string, a ...any) error {
	msg := fmt.Sprintf(format, a...)
	if err := f.errs.Errors().ToError(); err != nil {
		return fmt.Errorf("%s: %w", msg, err)
	}
	return fmterr.Internal(fmt.Errorf("generics returned false but no specific error for %q", msg))
}

// newInferFetcher returns a fetcher evaluating expressions in the file of the function
// with the interpreter of a function evaluator.
func (c coreFunc) newInferFetcher(fe *grapheval.FuncEval) (*inferFetcher, error) {
	fitp, err := fe.Interpreter().ForFile(c.fn.File())
	if err != nil {
		return nil, err
	}
	errs := &fmterr.Errors{}
	return &inferFetcher{
		Interpreter: fitp,
		errs:        errs.NewAppender(fitp.File().FileSet()),
	}, nil
}

// paramName returns the name of a parameter or an empty string if the parameter has no name.
func paramName(param *ir.Field) string {
	if param.Name == nil {
		return ""
	}
	return param.Name.Name
}

// argType returns the type of an argument used to infer the values of generic parameters.
// The type of an argument with an unknown type but a shape, for example a Python array,
// is the array type given by its shape.
func argType(arg hostio.Value) ir.Type {
	typ := arg.Type()
	shaper, isShaper := arg.(engine.EvalShaper)
	if !ir.IsUnknown(typ) || !isShaper {
		return typ
	}
	shape, err := shaper.EvalShape()
	if err != nil {
		// The argument is not an array.
		return typ
	}
	return ir.NewArrayType(&ast.ArrayType{}, ir.TypeFromKind(irkind.Kind(shape.DType)), ir.NewRank(shape.Dimensions))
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
		exprs[i] = ir.NewIdent(&ir.LocalVarStorage{Src: name, Typ: argType(arg)})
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

// infer returns the values of the generic parameters of the function not set yet
// inferred from the values of its arguments, as elements evaluated at compile time.
func (c coreFunc) infer(fe *grapheval.FuncEval, args []hostio.Value) ([]hostio.Value, error) {
	params := c.ftype.Params.Fields()
	if len(args) != len(params) {
		return nil, errors.Errorf("cannot infer the generic parameters of %s: got %d argument(s) but want %d", c.fn.Name(), len(args), len(params))
	}
	exprs, err := argExprs(params, args)
	if err != nil {
		return nil, err
	}
	fetcher, err := c.newInferFetcher(fe)
	if err != nil {
		return nil, err
	}
	// The generic parameters are inferred from the function type specialised with the values already set.
	inferred, ok := generics.Infer(fetcher, ir.NewFuncValExpr(ir.NewIdent(c.fn), c.fn).NewFType(c.ftype), exprs)
	if !ok {
		return nil, fetcher.errorf("cannot infer the generic parameters of %s", c.fn.Name())
	}
	// The inference skips the axes fixed by the values already set without comparing them to the arguments:
	// the arguments are checked against the parameter types once all the generic parameters are known.
	if err := hostio.CheckArgs(fetcher, inferred.FuncType(), args); err != nil {
		return nil, fmt.Errorf("in call to %s: %w", c.fn.Name(), err)
	}
	return c.evalGenValues(fetcher, inferred.FuncType().GenParams.Values, len(c.genArgs))
}

// specialise returns the type of the function specialised with the value of its next generic parameter.
// ftype is the type of the function specialised with the values of the previous generic parameters.
func (c coreFunc) specialise(fe *grapheval.FuncEval, ftype *ir.FuncType, genArg hostio.Value) (*ir.FuncType, error) {
	fetcher, err := c.newInferFetcher(fe)
	if err != nil {
		return nil, err
	}
	// The next generic parameter is the first one not specialised yet.
	field := ftype.GenParams.Fields.Fields()[0]
	var genParam ir.GenericParam = ir.NewGenericNonTypeParam(field)
	if !ir.IsNonTypeGeneric(field.Type()) {
		genParam = ir.NewGenericTypeParam(field)
	}
	origField := genParam.OrigField()
	if err := hostio.CheckType(origField, genArg); err != nil {
		return nil, err
	}
	genEl, err := fe.InputConverter(c.fn).ElementFromArgValue(fetcher, origField, origField.Pos, genArg)
	if err != nil {
		return nil, err
	}
	genExpr, err := ir.ToSingleExpr(fetcher, origField.Name, genEl)
	if err != nil {
		return nil, err
	}
	genValues := slices.Clone(ftype.GenParams.Values)
	var ok bool
	genValues[origField.Pos], ok = genParam.Assign(fetcher, genExpr)
	if !ok {
		return nil, fetcher.errorf("cannot assign parameter %s in %s", paramName(origField), c.fn.Name())
	}
	// Specialise the function as the builder does for fn[genArg].
	fun := ir.NewFuncValExpr(ir.NewIdent(c.fn), c.fn).NewFType(ftype)
	specExpr := &ir.SpecTypeExpr{
		Src: &ast.IndexExpr{
			X:     fun.Expr(),
			Index: genExpr.Expr(),
		},
		X:     fun,
		Index: genExpr,
	}
	fun, ok = generics.SpecialiseParams(fetcher, specExpr, fun, genValues)
	if !ok {
		return nil, fetcher.errorf("cannot specialise function type %s", c.fn.Name())
	}
	return fun.FuncType(), nil
}

// leadingGenericValues returns the contiguous leading non-nil receiver generic values
// up to the number of generic parameters declared on ftype.
// Unspecialised generic types pre-allocate nil slots via ir.GenericParams.SetFields.
func leadingGenericValues(named *ir.NamedType, ftype *ir.FuncType) []ir.GenericValue {
	if named == nil || ftype == nil {
		return nil
	}
	values := named.GenParams.Values[:min(len(named.GenParams.Values), ftype.GenParams.Fields.Len())]
	for i, val := range values {
		if val == nil {
			return values[:i]
		}
	}
	return values
}

// specialiseMethod evaluates leading receiver generic values and binds them sequentially via BuildGen.
func (s *PackageCompileSetup) specialiseMethod(fn Func, decl *ir.FuncDecl, recvValues []ir.GenericValue) (Func, error) {
	fe, err := grapheval.New(s.devSetup.Device(), decl.FullyQualifiedName(), s.devSetup.opts)
	if err != nil {
		return nil, err
	}
	fetcher, err := coreFunc{pkg: s, fn: decl}.newInferFetcher(fe)
	if err != nil {
		return nil, err
	}
	for _, recvVal := range recvValues {
		genVal, err := evalGenValue(fetcher, recvVal)
		if err != nil {
			return nil, err
		}
		if fn, err = fn.BuildGen(genVal); err != nil {
			return nil, err
		}
	}
	return fn, nil
}
