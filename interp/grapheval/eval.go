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

// Package grapheval implements the evaluation of core GX functions.
package grapheval

import (
	"fmt"

	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/options"
	"github.com/gx-org/gx/api/trace"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/internal/togo"
	"github.com/gx-org/gx/internal/tracer/cfunc"
	"github.com/gx-org/gx/internal/tracer/processor"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
)

func registryForOps(importer ir.Importer, ao *Ops) *engine.Registry {
	return &engine.Registry{
		Importer:       importer,
		CompEvalEngine: compeval.Engine(),
		HostEngine:     ao,
		Processor:      ao.process,
		Runners:        interp.Runners(),
		Trace:          ao.process.RegisterTrace,
	}
}

// newRegistry returns a new evaluator given a elements.
func newRegistry(importer ir.Importer, pr *processor.Processor, gr compute.Function) (*engine.Registry, *Ops) {
	ao := &Ops{
		graph:   gr,
		process: pr,
	}
	return registryForOps(importer, ao), ao
}

// GraphFromElement returns a graph and its output template elements given an element.
// Used for control.While.
func GraphFromElement(env *engine.Env, call *ir.FuncCallExpr, el ir.Element, args []ir.Element) (compute.Function, []ir.Element, error) {
	fn, ok := el.(engine.Func)
	if !ok {
		return nil, nil, errors.Errorf("cannot get a graph from %T", el)
	}
	subGraph, err := env.Engine().Graph().Closure()
	if err != nil {
		return nil, nil, err
	}
	proc := processor.New()
	subOps := &Ops{
		graph:   subGraph,
		process: proc,
	}
	subReg := registryForOps(env.Registry().Importer, subOps)
	fnIR := fn.FuncIR()
	fType, err := cast.To[*ir.FuncType](fn.Type())
	if err != nil {
		return nil, nil, err
	}
	vis := newInputVisitor(subOps, fType, fnIR.File())
	paramFields := fType.Params.Fields()
	subArgs := make([]ir.Element, len(paramFields))
	for i, param := range paramFields {
		var err error
		subArgs[i], err = vis.visitArg(param, i, args[i])
		if err != nil {
			return nil, nil, err
		}
	}
	subEnv := env.Sub(subReg, subOps)
	outElts, err := fn.Call(subEnv, call, fType, nil, subArgs)
	if err != nil {
		return nil, nil, err
	}
	outNodes, _, err := materialise.Flatten(subOps, outElts...)
	if err != nil {
		return nil, nil, err
	}
	if err := subGraph.Return(outNodes, nil); err != nil {
		return nil, nil, err
	}
	return subGraph, outElts, nil
}

// TraceFuncIntoGraph traces el (a GX function, possibly generic) into subGraph
// with the given generic arguments and concrete argument elements. For each
// argument i where isParam is nil or isParam[i] is true, a new parameter is
// added to subGraph with the concrete type and shape of args[i]; otherwise
// args[i] is passed through directly (for host arguments such as axis indices).
// If subGraph is nil, a new closure of env.Engine().Graph() is created. It
// returns the traced graph and its output elements.
func TraceFuncIntoGraph(
	env *engine.Env,
	call *ir.FuncCallExpr,
	subGraph compute.Function,
	el ir.Element,
	genArgs, args []ir.Element,
	isParam []bool,
) (compute.Function, []ir.Element, error) {
	fn, ok := el.(engine.Func)
	if !ok {
		return nil, nil, errors.Errorf("cannot get a graph from %T", el)
	}
	if subGraph == nil {
		var err error
		subGraph, err = env.Engine().Graph().Closure()
		if err != nil {
			return nil, nil, err
		}
	}
	proc := processor.New()
	subOps := &Ops{
		graph:   subGraph,
		process: proc,
	}
	subReg := registryForOps(env.Registry().Importer, subOps)
	fnIR := fn.FuncIR()
	fType, err := cast.To[*ir.FuncType](fn.Type())
	if err != nil {
		return nil, nil, err
	}
	callee := newCallee(fnIR).NewFType(fType)
	fType, err = interp.ConcreteFuncType(env, callee, genArgs)
	if err != nil {
		return nil, nil, err
	}
	vis := newInputVisitor(subOps, fType, fnIR.File())
	paramFields := fType.Params.Fields()
	if len(args) != len(paramFields) {
		return nil, nil, errors.Errorf("function %s expects %d arguments, got %d", fnIR.ReferString(env.File()), len(paramFields), len(args))
	}
	subArgs := make([]ir.Element, len(paramFields))
	for i, param := range paramFields {
		if isParam != nil && i < len(isParam) && !isParam[i] {
			subArgs[i] = args[i]
			continue
		}
		argType := args[i].Type()
		if argType == nil {
			argType = param.Type()
		}
		subArgs[i], err = vis.newRootArg(param, argType, parameterFetcher{paramIndex: i}, args[i])
		if err != nil {
			return nil, nil, err
		}
	}
	traceCall := &ir.FuncCallExpr{
		Src:    &ast.CallExpr{Fun: callee.Expr()},
		Callee: callee.NewFType(fType),
	}
	if call != nil && call.Src != nil && call.Src.Fun != nil {
		// Report errors at the call site.
		traceCall.Src = call.Src
	}
	subEnv := env.Sub(subReg, subOps)
	outElts, err := fn.Call(subEnv, traceCall, fType, genArgs, subArgs)
	if err != nil {
		return nil, nil, err
	}
	outNodes, _, err := materialise.Flatten(subOps, outElts...)
	if err != nil {
		return nil, nil, err
	}
	if err := subGraph.Return(outNodes, nil); err != nil {
		return nil, nil, err
	}
	return subGraph, outElts, nil
}

func newCallee(fn ir.Func) *ir.FuncValExpr {
	var x ir.Expr = &ir.Ident{Src: &ast.Ident{Name: "fn"}}
	switch fnT := fn.(type) {
	case ir.PkgFunc:
		x = ir.NewIdent(fnT)
	case *ir.FuncLit:
		x = fnT
	}
	return ir.NewFuncValExpr(x, fn)
}

// CompiledFunc is a function compiled for a given receiver and argument shapes
// which is ready to run.
type CompiledFunc interface {
	// Run the function for the given GX values.
	Run(receiver hostio.Value, args []hostio.Value, tracer trace.Callback) ([]hostio.Value, error)
}

// FuncEval evaluates a function given some argument.
type FuncEval struct {
	itp *interp.Base
	bld compute.Builder
	mat *Ops
}

// New returns a new graph func evaluator.
func New(dev *api.Device, name string, options []options.PackageOption) (*FuncEval, error) {
	return newFuncEval(dev, name, options, processor.New())
}

func newFuncEval(dev *api.Device, name string, options []options.PackageOption, proc *processor.Processor) (*FuncEval, error) {
	builder := dev.Runtime().Backend().Builder(name)
	reg, mat := newRegistry(dev.Runtime().Builder(), proc, builder.Main())
	itp, err := interp.New(reg, options)
	if err != nil {
		return nil, err
	}
	return &FuncEval{
		itp: itp,
		mat: mat,
		bld: builder,
	}, nil
}

// Interpreter used by the evaluator.
func (fe *FuncEval) Interpreter() *interp.Base {
	return fe.itp
}

// InputConverter returns the converter of the inputs of a function into elements.
func (fe *FuncEval) InputConverter(fn ir.Func) hostio.InputConverter {
	return newInputVisitor(fe.mat, fn.FuncType(), fn.File())
}

// Trace a function and returns a runner to run the function on the device.
func Trace(dev *api.Device, fn *ir.FuncDecl, receiver hostio.Value, args []hostio.Value, options []options.PackageOption) (_ CompiledFunc, err error) {
	defer func() {
		if err != nil {
			recvName := ""
			if recv := fn.FType.ReceiverField(); recv != nil && recv.Name != nil {
				recvName = recv.Name.Name + "."
			}
			err = fmt.Errorf("%s.%s%s evaluation error:\n%w", fn.File().Package.Path(), recvName, fn.Name(), err)
		}
		err = fmterr.ToStackTraceError(err)
	}()
	// Process arguments init.
	fc := &togo.FuncInputs{Receiver: receiver, Args: hostio.ToElements(args)}
	proc, err := processor.New().ProcessInits(fc)
	if err != nil {
		return nil, err
	}
	fe, err := newFuncEval(dev, fn.FullyQualifiedName(), options, proc)
	if err != nil {
		return nil, err
	}
	// Interpret the function with the evaluator to build the graph.
	// The evaluation returns a single output element.
	outs, err := fe.itp.EvalFunc(newInputVisitor(fe.mat, fn.FuncType(), fn.File()), fn, receiver, args)
	if err != nil {
		return nil, err
	}
	// Compile the resulting graph given the output element.
	return cfunc.Compile(dev, fn, proc, fe.mat, fe.bld, outs)
}

// TraceAndRun traces fn, runs it on dev, transfers its outputs to the host,
// and releases the device buffers of the outputs.
func TraceAndRun(dev *api.Device, fn *ir.FuncDecl, recv hostio.Value, args []hostio.Value, options []options.PackageOption, tracer trace.Callback) ([]hostio.Value, error) {
	compiled, err := Trace(dev, fn, recv, args, options)
	if err != nil {
		return nil, err
	}
	outs, err := compiled.Run(recv, args, tracer)
	if err != nil {
		return nil, err
	}
	defer elements.Finalize(outs...)
	return hostio.ToHost(outs)
}
