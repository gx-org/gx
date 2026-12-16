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

package testrtm

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/options"
	"github.com/gx-org/gx/api/trace"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/grapheval"
)

// Runner runs test functions.
type Runner struct {
	dev *api.Device
}

// NewRunner returns a test runner given a device.
func NewRunner(rtm *api.Runtime, devID int) (*Runner, error) {
	dev, err := rtm.Device(devID)
	if err != nil {
		return nil, err
	}
	return NewRunnerDevice(dev), nil
}

// NewRunnerDevice returns a new runner given a device.
func NewRunnerDevice(dev *api.Device) *Runner {
	return &Runner{dev: dev}
}

// Run compiles a function into a XLA graph, runs it, and returns the result.
func (r *Runner) Run(fn *ir.FuncDecl, options []options.PackageOption) ([]hostio.Value, string, error) {
	return r.RunWithArgs(fn, nil, nil, options)
}

func (r *Runner) runEager(fn *ir.FuncDecl, recv hostio.Value, args []hostio.Value, options []options.PackageOption, rec *trace.Recorder) ([]hostio.Value, error) {
	outs, err := eagereval.Run(r.dev, fn, recv, args, options, rec)
	if err != nil {
		return nil, err
	}
	defer elements.Finalize(outs...)
	return hostio.ToHost(outs)
}

// RunWithArgs runs a function on the runner's device and returns its host outputs and formatted output.
func (r *Runner) RunWithArgs(fn *ir.FuncDecl, recv hostio.Value, args []hostio.Value, options []options.PackageOption) ([]hostio.Value, string, error) {
	var rec trace.Recorder
	var outs []hostio.Value
	var err error
	if _, ok := r.dev.Runtime().Backend().(eagereval.EagerBackend); ok {
		outs, err = r.runEager(fn, recv, args, options, &rec)
	} else {
		outs, err = grapheval.TraceAndRun(r.dev, fn, recv, args, options, &rec)
	}
	if err != nil {
		return nil, "", err
	}
	all := testbuild.BuildGot(outs, func(val hostio.Value) string {
		return ir.DefineString(fn.File(), val)
	})
	all += "\n" + trace.Format(rec.Calls)
	all = strings.TrimSpace(all)
	return outs, all, nil
}

// Test runs a GX test and returns an error if the test fails.
func (r *Runner) Test(fn *ir.FuncDecl, options []options.PackageOption) error {
	values, got, err := r.Run(fn, options)
	if err != nil {
		return fmt.Errorf("runner.Run error:\n%+v", err)
	}
	return testbuild.CheckOutput(fn, values, got)
}

// RunAll compiles and runs all the test at a specified path.
// Returns the number of tests that have been run.
func RunAll(t *testing.T, rtm *api.Runtime, pkg *ir.Package) {
	fns, err := testbuild.MustFindTests(pkg, false)
	if err != nil {
		t.Errorf("\n%+v", err)
		return
	}
	options, err := BuildCompileOptions(rtm, pkg)
	if err != nil {
		t.Errorf("\n%+v", err)
		return
	}
	tRunner, err := NewRunner(rtm, 0)
	if err != nil {
		t.Errorf("\n%+v", err)
		return
	}
	numTests := 0
	for _, fn := range fns {
		name := fn.File().Package.Name.Name + "." + fn.Name()
		t.Run(name, func(t *testing.T) {
			numTests++
			if err := tRunner.Test(fn, options); err != nil {
				t.Error(err)
			}
		})
	}
	if numTests == 0 {
		t.Errorf("no test found in %s", pkg.Path())
	}
}
