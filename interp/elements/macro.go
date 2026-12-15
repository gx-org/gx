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

package elements

import (
	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/engine"
)

// Macro is a macro function to build synthetic functions.
type Macro struct {
	macro *ir.Macro
}

// NewMacro creates a new macro given its definition and a receiver.
func NewMacro(fn *ir.Macro) engine.Func {
	return &Macro{macro: fn}
}

// FuncIR returns the macro function.
func (f *Macro) FuncIR() ir.Func {
	return f.macro
}

// Recv returns the receiver of the macro function.
func (f *Macro) Recv() *engine.Receiver {
	// A macro cannot be a method.
	return nil
}

// Call the macro to build the synthetic element.
func (f *Macro) Call(fctx *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, genArgs, args []ir.Element) ([]ir.Element, error) {
	if f.macro.BuildSynthetic == nil {
		return nil, errors.Errorf("macro %s.%s has no implementation to build the synthetic function type", f.macro.FFile.Package.Name.Name, f.macro.Name())
	}
	el, err := f.macro.BuildSynthetic(fctx.File(), call, f.macro, args)
	return []ir.Element{el}, err
}

// MacroIR of the macro function.
func (f *Macro) MacroIR() *ir.Macro {
	return f.macro
}

// Name of the macro.
func (f *Macro) Name() string {
	return f.macro.File().Package.Name.Name + "." + f.macro.Name()
}

// Type returns the type of the function.
func (f *Macro) Type() ir.Type {
	return f.macro.Type()
}
