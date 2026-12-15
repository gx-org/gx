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

package rand

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

func evalRNGBitGenerator(
	env *engine.Env,
	call *ir.FuncCallExpr,
	fType *ir.FuncType,
	recv ir.Element,
	genArgs, args []ir.Element,
	algorithm compute.RNGAlgorithm,
	dtype dtypes.DType,
) ([]ir.Element, error) {
	source, err := elements.ToNamedType(recv)
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	sourceStruct := ir.Underlying(source.Type()).(*ir.StructType)
	stateArray := sourceStruct.Fields.FindField("state")
	field, err := source.Select(env, &ir.SelectorExpr{
		X:    call,
		Stor: stateArray.Storage(),
	})
	if err != nil {
		return nil, err
	}
	eng := env.Engine()
	stateNode, err := materialise.Element(mat, field)
	if err != nil {
		return nil, err
	}
	dimensions, err := elements.AxesFromElement(genArgs[0])
	if err != nil {
		return nil, err
	}
	bckGraph := eng.Graph()
	targetShape := shapes.Shape{DType: dtype, Dimensions: dimensions}
	newState, values, err := bckGraph.RNGBitGenerator(stateNode, targetShape, algorithm)
	if err != nil {
		return nil, err
	}

	stateElement, err := materialise.ElementFromNode(env.ExprEval(), mat, newState, stateArray.Storage().Type())
	if err != nil {
		return nil, err
	}
	valuesElement, err := materialise.ElementFromNode(env.ExprEval(), mat, values, fType.Results.Fields()[1].Type())
	if err != nil {
		return nil, err
	}
	strt, err := elements.NewStruct(
		sourceStruct,
		map[string]ir.Element{"state": stateElement[0]},
	)
	if err != nil {
		return nil, err
	}
	return []ir.Element{
		elements.NewNamedType(source.TypeMethods(), strt),
		valuesElement[0],
	}, nil
}

func buildRNGBitGenerator(name string, algorithm compute.RNGAlgorithm, dtype dtypes.DType) builtin.Builder {
	return builtin.ImplementBuiltin(name, func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		return evalRNGBitGenerator(env, call, fType, recv, genArgs, args, algorithm, dtype)
	})
}
