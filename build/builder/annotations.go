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

package builder

import (
	"github.com/gx-org/gx/src/gx/ast"
)

const annotatePrefix = "gx:@"

type annotateFuncFromMacro struct {
	function
	macroCall *callExpr
}

func processFuncAnnotation(pscope procScope, src *ast.FuncDecl, fn function, macroCall *callExpr) function {
	return &annotateFuncFromMacro{
		function:  fn,
		macroCall: macroCall,
	}
}

func (m *annotateFuncFromMacro) buildAnnotations(fScope *fileResolveScope, fn *irFunc) bool {
	ok := m.function.buildAnnotations(fScope, fn)
	if !ok {
		return false
	}
	fnScope, ok := newFuncScope(newOwnerScope(fScope, fn.irFunc), fn.irFunc.FuncType())
	if !ok {
		return false
	}
	compEval, ok := fnScope.compEval()
	if !ok {
		return false
	}
	call, annotator, ok := evalFuncAnnotator(fnScope, compEval, m.macroCall)
	if !ok {
		return false
	}
	args, ok := evalCallArgs(fnScope, compEval, call)
	if !ok {
		return false
	}
	return annotator.Annotate(compEval, fn.irFunc, call, args)
}
