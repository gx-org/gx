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

package ir

import (
	"fmt"
	"maps"

	"github.com/gx-org/gx/src/gx/ast"
)

type builtinStorage struct {
	name *ast.Ident
	val  Expr
}

func (*builtinStorage) node()         {}
func (*builtinStorage) storage()      {}
func (*builtinStorage) storageValue() {}

func (s *builtinStorage) Node() ast.Node {
	return s.name
}

func (s *builtinStorage) NameDef() *ast.Ident {
	return s.name
}

func (s *builtinStorage) Type() Type {
	return s.val.Type()
}

func (s *builtinStorage) Value(Expr) Expr {
	return s.val
}

// Same returns true if the other storage is this storage.
func (s *builtinStorage) Same(o Storage) bool {
	return Storage(s) == o
}

// Unroll returns the name of the builtin storage.
func (s *builtinStorage) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return s.name, true
}

func (s *builtinStorage) Visit(f Finder) {
	considerPtr(f, s, s.name)
}

const numGXBuiltins = 22

var builtins = make(map[Storage]bool, numGXBuiltins)

func registerLanguageBuiltins(stor StorageWithValue) StorageWithValue {
	if len(builtins) > numGXBuiltins {
		var names []string
		for k := range maps.Keys(builtins) {
			names = append(names, k.NameDef().Name)
		}
		// Check that builtins are not registered multiple times.
		panic(fmt.Sprintf("too many GX builtins registered. Registering %s in %v", stor.NameDef().Name, names))
	}
	builtins[stor] = true
	return stor
}

// BuiltinStorage stores a value in a builtin language storage.
func BuiltinStorage(name string, val Expr) StorageWithValue {
	return registerLanguageBuiltins(&builtinStorage{
		name: &ast.Ident{Name: name},
		val:  val,
	})
}

// BuiltinFunction registers a language builtin function.
func BuiltinFunction(impl FuncImpl) StorageWithValue {
	return registerLanguageBuiltins(&FuncBuiltin{
		Src:  &ast.FuncDecl{Name: &ast.Ident{Name: impl.Name()}},
		Impl: impl,
	})
}

// BuiltinKeywordMacro registers a language builtin macro.
func BuiltinKeywordMacro(name string, impl MacroKeywordImpl) StorageWithValue {
	return registerLanguageBuiltins(&MacroKeyword{
		MetaCore: MetaCore{
			Src: &ast.FuncDecl{Name: &ast.Ident{Name: name}},
		},
		BuildSynthetic: impl,
	})
}

// IsBuiltin returns true if the storage is GX language builtin (e.g. true, float32, append, ...)
func IsBuiltin(stor Storage) bool {
	switch stor.(type) {
	case *FuncKeyword, *MacroKeyword:
		// Builtin functions (e.g. append, len, trace) and keyword macros
		// (e.g. varargsindex) are created per interpreter rather than
		// registered in builtins.
		return true
	}
	return builtins[stor]
}

var (
	falseStorage = BuiltinStorage("false", False())
	trueStorage  = BuiltinStorage("true", True())
)

// FalseStorage returns the storage for the value of true.
func FalseStorage() StorageWithValue {
	return falseStorage
}

// TrueStorage returns the storage for the value of true.
func TrueStorage() StorageWithValue {
	return trueStorage
}
