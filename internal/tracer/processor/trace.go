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

package processor

import (
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/flatten"
)

// TraceCallback is called when the trace builtin is invoked
// in GX source code.
type TraceCallback[T any] interface {
	Trace(file *ir.File, call *ir.FuncCallExpr, values []T) error
}

type traceProcessor struct {
	file   *ir.File
	call   *ir.FuncCallExpr
	traced []ir.Element
}

func parseTrace[T any](t *traceProcessor, tracer TraceCallback[T], parser *flatten.Parser, unflatten func(*flatten.Parser, ir.Element) (T, error)) error {
	vals := make([]T, len(t.traced))
	for i, tr := range t.traced {
		var err error
		vals[i], err = unflatten(parser, tr)
		if err != nil {
			return err
		}
	}
	return tracer.Trace(t.file, t.call, vals)
}

type traces struct {
	traces  []*traceProcessor
	flatten []ir.Element
}

// RegisterTrace registers a call to the trace builtin.
func (ts *traces) RegisterTrace(ctx ir.Evaluator, call *ir.FuncCallExpr, args []ir.Element) error {
	ts.traces = append(ts.traces, &traceProcessor{
		file:   ctx.File(),
		call:   call,
		traced: args,
	})
	for _, arg := range args {
		flatten, err := flatten.Flatten(arg)
		if err != nil {
			return err
		}
		ts.flatten = append(ts.flatten, flatten...)
	}
	return nil
}

// ProcessTraces processes the graph outputs related to traces.
func ProcessTraces[T any](p *Processor, tracer TraceCallback[T], aux []compute.Buffer, unflatten func(*flatten.Parser, ir.Element) (T, error)) error {
	if tracer == nil || len(p.traces.traces) == 0 {
		return nil
	}
	parser := flatten.NewParser(aux)
	for _, trace := range p.traces.traces {
		if err := parseTrace(trace, tracer, parser, unflatten); err != nil {
			return err
		}
	}
	return nil
}

// Traces returns a tuple of all the trace nodes.
func (ts *traces) Traces() []ir.Element {
	return ts.flatten
}
