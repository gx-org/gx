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

// Package tests provides common builders and importers for GX tests.
package tests

import (
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/importers/embedpkg"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/stdlib"
	"github.com/gx-org/gx/tests/rtpackages/base"
	"github.com/gx-org/gx/tests/testpkgs"
)

// Importers used for testing.
var Importers = []importers.Importer{
	testpkgs.TestMacros,
	testpkgs.TestMacroError,
	testpkgs.TestCPUndef,
	testpkgs.TestGenerics,
	testpkgs.TestUnknown,
	testpkgs.TestFieldPaths,
	testpkgs.TestPkg1,
	testpkgs.TestGradTarget,
	testpkgs.TestSamePkgBuiltin,
	base.New(),
	stdlib.Importer(),
	embedpkg.New(),
}

// NewBuilder returns a new builder given some importers.
// An additional importer to load test files is automatically added.
func NewBuilder() *builder.Builder {
	return builder.New(Importers...)
}
