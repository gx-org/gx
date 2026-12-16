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

// Package dtype provides the functions in the dtype GX standard library.
package dtype

import (
	"fmt"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

// Package description of the GX dtype package.
var Package = builtin.PackageBuilder{
	FullPath: "dtype",
	Builders: []builtin.Builder{
		builtin.ParseSource(),
		builtin.ImplementBuiltin("Reinterpret", evalReinterpret),
	},
}

func evalReinterpret(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	mat := builtin.Materialiser(env)
	argNode, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	retType := fType.Results.List[0].Type.Val()
	arrayType, ok := ir.Underlying(retType).(ir.ArrayType)
	if !ok {
		return nil, fmt.Errorf("%T is not an array type", retType)
	}
	dtype := arrayType.DataType().Kind().DType()
	gr := env.Engine().Graph()
	op, err := gr.Bitcast(argNode, dtype)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
