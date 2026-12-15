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

// Package num provides the functions in the num GX standard library.
package num

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/stdlib/builtin"
)

// Package description of the GX num package.
var Package = builtin.PackageBuilder{
	FullPath: "num",
	Builders: []builtin.Builder{
		builtin.ParseSource("num.gx"),
		builtin.ImplementBuiltin("ArgMax", evalArgMax),
		builtin.ImplementBuiltin("ArgMaxOut", evalArgMaxOut),
		builtin.ImplementBuiltin("ArgMin", evalArgMin),
		builtin.ImplementBuiltin("ArgMinOut", evalArgMinOut),
		builtin.ImplementBuiltin("Iota", evalIota),
		builtin.ImplementBuiltin("IotaFull", evalIotaFull),
		builtin.ImplementBuiltin("ReduceMax", evalReduceMax),
		buildReduce("ReduceMin", func(g compute.Function) reduceFunc { return g.ReduceMin }),
		buildReduce("ReduceProduct", func(g compute.Function) reduceFunc { return g.ReduceProduct }),
		buildReduce("ReduceBitwiseAnd", func(g compute.Function) reduceFunc { return g.ReduceBitwiseAnd }),
		buildReduce("ReduceBitwiseOr", func(g compute.Function) reduceFunc { return g.ReduceBitwiseOr }),
		buildReduce("ReduceBitwiseXor", func(g compute.Function) reduceFunc { return g.ReduceBitwiseXor }),
		buildReduce("ReduceLogicalAnd", func(g compute.Function) reduceFunc { return g.ReduceLogicalAnd }),
		buildReduce("ReduceLogicalOr", func(g compute.Function) reduceFunc { return g.ReduceLogicalOr }),
		buildReduce("ReduceLogicalXor", func(g compute.Function) reduceFunc { return g.ReduceLogicalXor }),
		builtin.ImplementBuiltin("MatMul", evalDotGeneral),
		builtin.ImplementBuiltin("MatVecMul", evalDotGeneral),
		builtin.ImplementBuiltin("VecMatMul", evalDotGeneral),
		builtin.ImplementBuiltin("Dot", evalDotGeneral),
		builtin.ImplementBuiltin("Sum", evalReduceSum),
		builtin.ImplementBuiltin("einsumAxes", evalEinsumAxes),
		builtin.ImplementBuiltin("Einsum", evalEinsum),
		builtin.ImplementBuiltin("EinsumAcc", evalEinsumAcc),
		builtin.ImplementBuiltin("EinsumOut", evalEinsumOut),
		builtin.ImplementBuiltin("EinsumAccOut", evalEinsumAccOut),
		builtin.ImplementBuiltin("whereShape", evalWhereShape),
		builtin.ImplementBuiltin("Where", evalWhere),
		builtin.ImplementBuiltin("convGeneralShape", evalConvGeneralShape),
		builtin.ImplementBuiltin("ConvGeneral", evalConvGeneral),
		builtin.ImplementBuiltin("reduceWindowShape", evalReduceWindowShape),
		builtin.ImplementBuiltin("ReduceWindowSum", evalReduceWindow(compute.ReduceOpSum)),
		builtin.ImplementBuiltin("ReduceWindowProduct", evalReduceWindow(compute.ReduceOpProduct)),
		builtin.ImplementBuiltin("ReduceWindowMax", evalReduceWindow(compute.ReduceOpMax)),
		builtin.ImplementBuiltin("ReduceWindowMin", evalReduceWindow(compute.ReduceOpMin)),
		builtin.ImplementBuiltin("Identity", evalIdentity),
		builtin.ImplementBuiltin("selectAndScatterShape", evalSelectAndScatterShape),
		buildSelectAndScatter("SelectAndScatterMax", func(g compute.Function) selectAndScatterFunc { return g.SelectAndScatterMax }),
		buildSelectAndScatter("SelectAndScatterMin", func(g compute.Function) selectAndScatterFunc { return g.SelectAndScatterMin }),
		builtin.ImplementBuiltin("checkReverseAxes", checkReverseAxes),
		builtin.ImplementBuiltin("Reverse", evalReverse),
	},
}

func evalIdentity(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := env.Engine().Graph().Identity(x)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}

func evalDotGeneral(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	mat := builtin.Materialiser(env)
	xNode, xShape, err := materialise.ElementWithShape(mat, args[0])
	if err != nil {
		return nil, err
	}
	yNode, err := materialise.Element(mat, args[1])
	if err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.DotGeneral(xNode, []int{len(xShape.Dimensions) - 1}, nil, yNode, []int{0}, nil, compute.DotGeneralConfig{})
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}

func evalArgMinMax(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, genArgs, args []ir.Element, outputDType dtypes.DType, isMin bool) ([]ir.Element, error) {
	mat := builtin.Materialiser(env)
	argNode, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	axisIndex, err := elements.IntFromElement(genArgs[0])
	if err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.ArgMinMax(argNode, int(axisIndex), outputDType, isMin)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}

func evalArgMax(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	return evalArgMinMax(env, call, fType, genArgs, args, irkind.Int.DType(), false)
}

func evalArgMin(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	return evalArgMinMax(env, call, fType, genArgs, args, irkind.Int.DType(), true)
}

func evalArgMaxOut(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	outputDType, err := elements.DTypeFromElement(genArgs[1])
	if err != nil {
		return nil, err
	}
	return evalArgMinMax(env, call, fType, genArgs, args, outputDType, false)
}

func evalArgMinOut(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	outputDType, err := elements.DTypeFromElement(genArgs[1])
	if err != nil {
		return nil, err
	}
	return evalArgMinMax(env, call, fType, genArgs, args, outputDType, true)
}

func evalReduce(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element, reduce func(x compute.Value, axes ...int) (compute.Value, error)) ([]ir.Element, error) {
	axisIndices, err := elements.Map(elements.IntFromElement, genArgs[0])
	if err != nil {
		return nil, err
	}
	if len(axisIndices) == 0 {
		return []ir.Element{args[0]}, nil
	}
	mat := builtin.Materialiser(env)
	x, err := materialise.Element(mat, args[0])
	if err != nil {
		return nil, err
	}
	op, err := reduce(x, axisIndices...)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}

func evalReduceSum(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	return evalReduce(env, call, fType, recv, genArgs, args, env.Engine().Graph().ReduceSum)
}

func evalReduceMax(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	return evalReduce(env, call, fType, recv, genArgs, args, env.Engine().Graph().ReduceMax)
}

type reduceFunc = func(x compute.Value, axes ...int) (compute.Value, error)

func buildReduce(name string, f func(graph compute.Function) reduceFunc) builtin.Builder {
	return builtin.ImplementBuiltin(name, func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		return evalReduce(env, call, fType, recv, genArgs, args, f(env.Engine().Graph()))
	})
}
