// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package testdata stores the GX test files for the builder.
package testdata

import (
	"embed"

	"github.com/gx-org/gx/build/builder/testbuild"
)

//go:embed *.gx arrayslices/*.gx bfloat16/*.gx bools/*.gx builtins/*.gx calls/*.gx cast/*.gx compeval/*.gx const/*.gx control/*.gx core/*.gx core/decoy.gx/decoy.md einsum/*.gx ellipsis/*.gx errors/*.gx fieldpaths/*.gx forloops/*.gx funclits/*.gx generics/*.gx ifstmts/*.gx imports/*.gx infer/*.gx macros/*.gx namedtype/*.gx nn/*.gx nontypes/*.gx numbers/*.gx range/*.gx require/*.gx rtpkg/*.gx scalars/*.gx slices/*.gx set/*.gx stmts/*.gx structs/*.gx traces/*.gx tuples/*.gx unary/*.gx unknown/*.gx unroll/*.gx vars/*.gx vjp/*.gx
var fs embed.FS

// Sources contains all the tests to run.
var Sources = &testbuild.SourceFolder{
	Name: "builder",
	FS:   fs,
}
