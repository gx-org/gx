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

package context

import (
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/scope"
	"github.com/gx-org/gx/src/gx/ast"
)

// Frame in the context.
type Frame struct {
	file  *ir.File
	scope *scope.RWScope[ir.Element]
}

// Define a new variable in the frame.
func (fr *Frame) Define(name *ast.Ident, value ir.Element) {
	if !ir.ValidIdent(name) {
		return
	}
	fr.defineS(name.Name, value)
}

func (fr *Frame) defineS(name string, value ir.Element) {
	fr.scope.Define(name, value)
}

// Assign a value to an existing name in the frame owning the value.
func (fr *Frame) Assign(name string, value ir.Element) error {
	return fr.scope.Assign(name, value)
}

// Find the element in the stack of frame given its identifier.
func (fr *Frame) Find(id *ast.Ident) (ir.Element, error) {
	value, exists := fr.scope.Find(id.Name)
	if !exists {
		return nil, fmterr.Errorf(fr.file.FileSet(), id, "undefined: %s", id.Name)
	}
	return value, nil
}

// String representation of the frame.
func (fr *Frame) String() string {
	return fr.scope.String()
}

// Keys returns all the defined keys.
func (fr *Frame) Keys() []string {
	var keys []string
	for k := range fr.scope.Items().Keys() {
		keys = append(keys, k)
	}
	return keys
}

type baseFrame struct {
	scope *scope.RWScope[ir.Element]
}

func (fr *baseFrame) Define(name string, value ir.Element) {
	fr.scope.Define(name, value)
}

func (fr *baseFrame) Assign(name string, value ir.Element) error {
	return fr.scope.Assign(name, value)
}

func (fr *baseFrame) Find(key string) (value ir.Element, ok bool) {
	return fr.scope.Find(key)
}

func (fr *baseFrame) String() string {
	return fr.scope.String()
}

type packageFrame struct {
	baseFrame
	pkg         *ir.Package
	el          ir.PackageElement
	fileToFrame map[*ir.File]*fileFrame
}

// ImportPackage imports a package as an element.
func (core *Core) ImportPackage(path string, stor ir.Storage) (ir.Element, error) {
	var errs fmterr.Errors
	pkg, err := core.importer.Import(path)
	if err != nil {
		errs.Append(err)
	}
	pFrame, err := core.packageFrame(pkg)
	if err != nil {
		errs.Append(err)
	}
	if !errs.Empty() {
		return nil, errs.ToError()
	}
	return core.interp.PackageToImport(pFrame.el, stor), nil
}

func (core *Core) packageFrame(pkg *ir.Package) (*packageFrame, error) {
	pkgFrame := core.packageToFrame[pkg]
	if pkgFrame != nil {
		return pkgFrame, nil
	}
	var parent scope.Scope[ir.Element]
	if core.builtin != nil {
		parent = core.builtin.scope
	}
	pkgFrame = &packageFrame{
		baseFrame: baseFrame{
			scope: scope.NewScope(parent),
		},
		pkg:         pkg,
		fileToFrame: make(map[*ir.File]*fileFrame),
	}
	core.packageToFrame[pkg] = pkgFrame
	var err error
	if pkg.Runtime == nil {
		pkgFrame.el, err = core.interp.InitPkgScope(pkg, pkgFrame.scope)
	} else {
		pkgFrame.el, err = pkg.Runtime()
	}
	return pkgFrame, err
}

type fileFrame struct {
	baseFrame
	parent *packageFrame
	file   *ir.File
}

func (fr *fileFrame) String() string {
	return fr.file.Name()
}

func (fr *packageFrame) fileFrame(core *Core, file *ir.File) (*fileFrame, error) {
	flFrame := fr.fileToFrame[file]
	if flFrame != nil {
		return flFrame, nil
	}
	flFrame = &fileFrame{
		baseFrame: baseFrame{
			scope: scope.NewScope(fr.scope),
		},
		parent: fr,
		file:   file,
	}
	var errs fmterr.Errors
	for _, imp := range file.Imports {
		el, err := core.ImportPackage(imp.Path, imp)
		if err != nil {
			errs.Append(err)
			break
		}
		flFrame.Define(imp.NameDef().Name, el)
	}
	fr.fileToFrame[file] = flFrame
	return flFrame, errs.ToError()
}

func (fr *fileFrame) pushFuncFrame(ctx *Context, fn ir.Func) *blockFrame {
	fnFrame := &functionFrame{
		parent:   fr,
		function: fn,
	}
	return ctx.pushFrame(&blockFrame{
		baseFrame: baseFrame{
			scope: scope.NewScope(fr.scope),
		},
		owner: fnFrame,
	})
}

type functionFrame struct {
	parent   *fileFrame
	function ir.Func
}

func (core *Core) fileFrame(file *ir.File) (*fileFrame, error) {
	var errs fmterr.Errors
	pkgFrame, err := core.packageFrame(file.Package)
	if err != nil {
		errs.Append(err)
	}
	fFrame, err := pkgFrame.fileFrame(core, file)
	if err != nil {
		errs.Append(err)
	}
	return fFrame, errs.ToError()
}

// PushFuncFrame pushes a function frame to the stack.
func (ctx *Context) PushFuncFrame(fn ir.Func) (*Frame, error) {
	flFrame, err := ctx.core.fileFrame(fn.File())
	if err != nil {
		return nil, err
	}
	fnFrame := flFrame.pushFuncFrame(ctx, fn)
	return &Frame{file: fn.File(), scope: fnFrame.scope}, nil
}

func (ctx *Context) newFuncLitContext(owner *functionFrame) *Context {
	roScope := ctx.currentFrame().scope.Collect()
	return &Context{
		core: ctx.core,
		stack: []*blockFrame{{
			baseFrame: baseFrame{
				scope: scope.NewScope(roScope),
			},
			owner: owner,
		}},
	}
}

// FuncLitFrame builds a read-only context for the evaluation of a function literal.
func (ctx *Context) FuncLitFrame(lit *ir.FuncLit) *Context {
	return ctx.newFuncLitContext(&functionFrame{
		parent:   ctx.currentFrame().owner.parent,
		function: lit,
	})
}

// Clone returns a context sharing the receiver's core and snapshotted scope in a
// fresh frame stack so isolated re-evaluation does not mutate the original frame.
func (ctx *Context) Clone() *Context {
	return ctx.newFuncLitContext(ctx.currentFrame().owner)
}

type blockFrame struct {
	baseFrame
	parent *blockFrame
	owner  *functionFrame
}

func (fr *blockFrame) String() string {
	if fr.owner.function == nil {
		return fr.owner.parent.String()
	}
	return fr.owner.function.ReferString(nil)
}

// PushBlockFrame pushes an empty new frame on the stack.
func (ctx *Context) PushBlockFrame() *Frame {
	parent := ctx.currentFrame()
	bFrame := ctx.pushFrame(&blockFrame{
		baseFrame: baseFrame{
			scope: scope.NewScope(parent.scope),
		},
		owner: parent.owner,
	})
	return &Frame{file: ctx.File(), scope: bFrame.scope}
}
