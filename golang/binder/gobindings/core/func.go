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

package core

import (
	"log"
	"slices"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/trace"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/binder/gobindings/core/proxies"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/grapheval"
)

// Func wraps a GX function, sometimes in a cache to prevent unnecessary recompilation.
type Func interface {
	Device() *api.Device
	Build(recv hostio.Value, args []hostio.Value) (grapheval.CompiledFunc, error)
	BuildGen(genArg hostio.Value) (Func, error)
	Compile() (grapheval.CompiledFunc, error)
	Infer(args []hostio.Value) ([]hostio.Value, error)
	Run(receiver hostio.Value, args []hostio.Value, tracer trace.Callback) ([]hostio.Value, error)
	Func() *ir.FuncDecl
	FuncType() *ir.FuncType
	Tracer() trace.Callback
}

type coreFunc struct {
	pkg *PackageCompileSetup
	fn  *ir.FuncDecl

	// genArgs are the values of the generic parameters set so far by BuildGen.
	genArgs []hostio.Value
	// ftype is the type of the function specialised with genArgs.
	ftype *ir.FuncType
}

// Func returns the function being cached.
func (c coreFunc) Func() *ir.FuncDecl {
	return c.fn
}

// FuncType returns the type of the function specialised with the values of the generic parameters
// set by BuildGen. The generic parameters whose values have been set are removed from the type.
func (c coreFunc) FuncType() *ir.FuncType {
	return c.ftype
}

// buildGen returns the function with the value of its next generic parameter set.
// The receiver is not modified so that it can be specialised with other values.
func (c coreFunc) buildGen(genArg hostio.Value) (coreFunc, error) {
	numGen := c.fn.FuncType().GenParams.Fields.Len()
	if len(c.genArgs) >= numGen {
		return coreFunc{}, errors.Errorf("%s has %d generic parameters: all their values have already been set", c.fn.Name(), numGen)
	}
	fe, err := grapheval.New(c.pkg.devSetup.Device(), c.fn.FullyQualifiedName(), c.pkg.devSetup.opts)
	if err != nil {
		return coreFunc{}, err
	}
	ftype, err := c.specialise(fe, c.ftype, genArg)
	if err != nil {
		return coreFunc{}, err
	}
	return coreFunc{
		pkg:     c.pkg,
		fn:      c.fn,
		genArgs: append(slices.Clone(c.genArgs), genArg),
		ftype:   ftype,
	}, nil
}

// Device on which the function is going to run.
func (c coreFunc) Device() *api.Device {
	return c.pkg.devSetup.Device()
}

// Tracer to use to run the function.
func (c coreFunc) Tracer() trace.Callback {
	return c.pkg.Tracer()
}

// funcCache provides a compilation cache for a function.
type funcCache struct {
	coreFunc

	runner   grapheval.CompiledFunc
	err      error
	initOnce sync.Once
}

// newFuncCache returns a runner cache given a function.
func newFuncCache(pkg *PackageCompileSetup, fn *ir.FuncDecl) Func {
	coreF := coreFunc{pkg: pkg, fn: fn, ftype: fn.FuncType()}
	if pkg.canCompileGraph() {
		return &funcCache{coreFunc: coreF}
	}
	return &funcNoCache{coreFunc: coreF}
}

func (c *funcCache) buildRunner(recv hostio.Value, args []hostio.Value) (_ grapheval.CompiledFunc, err error) {
	log.Printf("GX Tracing %s.%s with options %s", c.fn.FFile.Package.Name.Name, c.fn.Name(), optionsToString(c.pkg.devSetup.opts))
	now := time.Now()
	defer func() {
		log.Printf("GX Tracing %s.%s: DONE. Time: %v.", c.fn.FFile.Package.Name.Name, c.fn.Name(), time.Since(now))
	}()
	runner, err := grapheval.Trace(c.pkg.devSetup.device, c.fn, recv, args, c.pkg.devSetup.opts)
	if err != nil {
		return nil, err
	}
	return runner, nil
}

// Runner compiles the function if it has not been done before.
// Returns the function compiled or an error.
func (c *funcCache) Build(recv hostio.Value, args []hostio.Value) (grapheval.CompiledFunc, error) {
	c.initOnce.Do(func() {
		c.runner, c.err = c.buildRunner(recv, args)
	})
	return c.runner, c.err
}

// BuildGen returns a new function cache with the value of the next generic parameter set.
// The receiver is not modified so that it can be specialised with other values.
func (c *funcCache) BuildGen(genArg hostio.Value) (Func, error) {
	coreF, err := c.buildGen(genArg)
	if err != nil {
		return nil, err
	}
	return &funcCache{coreFunc: coreF}, nil
}

// Compile compiles a generic function given the values of its generic parameters set by BuildGen.
// The compiled function is then run given the values of the parameters only.
func (c *funcCache) Compile() (grapheval.CompiledFunc, error) {
	if numGen := c.fn.FuncType().GenParams.Fields.Len(); len(c.genArgs) != numGen {
		return nil, errors.Errorf("cannot compile %s: %d generic parameter values have been set but want %d", c.fn.Name(), len(c.genArgs), numGen)
	}
	fe, err := grapheval.New(c.pkg.devSetup.Device(), c.fn.FullyQualifiedName(), c.pkg.devSetup.opts)
	if err != nil {
		return nil, err
	}
	callArgs, err := proxies.Build(fe, c.fn, c.genArgs)
	if err != nil {
		return nil, err
	}
	runner, err := c.buildRunner(nil, slices.Concat(c.genArgs, callArgs))
	if err != nil {
		return nil, err
	}
	return &genRunner{runner: runner, genArgs: c.genArgs}, nil
}

// Infer infers the values of the generic parameters not set by BuildGen yet from the values of the arguments.
// The inferred values are returned as elements evaluated at compile time.
func (c *funcCache) Infer(args []hostio.Value) ([]hostio.Value, error) {
	fe, err := grapheval.New(c.pkg.devSetup.Device(), c.fn.FullyQualifiedName(), c.pkg.devSetup.opts)
	if err != nil {
		return nil, err
	}
	return c.infer(fe, args)
}

// genRunner runs a function compiled for given values of its generic parameters.
type genRunner struct {
	runner  grapheval.CompiledFunc
	genArgs []hostio.Value
}

// Run the function given the values of its parameters.
func (r *genRunner) Run(recv hostio.Value, args []hostio.Value, tracer trace.Callback) ([]hostio.Value, error) {
	return r.runner.Run(recv, slices.Concat(r.genArgs, args), tracer)
}

// Run compiles the function if it has not been done before and runs it.
// The values of the generic parameters set by BuildGen are passed before the arguments.
func (c *funcCache) Run(recv hostio.Value, args []hostio.Value, tracer trace.Callback) ([]hostio.Value, error) {
	if len(c.genArgs) > 0 {
		args = slices.Concat(c.genArgs, args)
	}
	runner, err := c.Build(recv, args)
	if err != nil {
		return nil, err
	}
	return runner.Run(recv, args, tracer)
}

// funcNoCache runs the function with no compile cache.
type funcNoCache struct {
	coreFunc
}

func (c *funcNoCache) Build(recv hostio.Value, args []hostio.Value) (grapheval.CompiledFunc, error) {
	return nil, errors.Errorf("cannot build a function for backend %T: does not support graph compilation", c.coreFunc.Device().Backend())
}

// BuildGen returns a new function with the value of the next generic parameter set.
// The receiver is not modified so that it can be specialised with other values.
func (c *funcNoCache) BuildGen(genArg hostio.Value) (Func, error) {
	coreF, err := c.buildGen(genArg)
	if err != nil {
		return nil, err
	}
	return &funcNoCache{coreFunc: coreF}, nil
}

func (c *funcNoCache) Compile() (grapheval.CompiledFunc, error) {
	return c.Build(nil, nil)
}

// Infer returns an error: inferring the values of generic parameters is only supported
// by backends compiling graphs.
func (c *funcNoCache) Infer(args []hostio.Value) ([]hostio.Value, error) {
	_, err := c.Build(nil, nil)
	return nil, err
}

// Run evaluates the function eagerly.
// The values of the generic parameters set by BuildGen are passed before the arguments.
func (c *funcNoCache) Run(recv hostio.Value, args []hostio.Value, tracer trace.Callback) ([]hostio.Value, error) {
	if len(c.genArgs) > 0 {
		args = slices.Concat(c.genArgs, args)
	}
	return eagereval.Run(c.pkg.devSetup.device, c.fn, recv, args, c.pkg.devSetup.opts, tracer)
}

// GXValues returns the GX values of Go values.
func GXValues(vals ...types.Bridger) []hostio.Value {
	var gxVals []hostio.Value
	for _, val := range vals {
		gxVals = append(gxVals, val.Bridge().GXValue())
	}
	return gxVals
}
