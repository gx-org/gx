package control

import (
	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/builtins"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/builtin"
)

type ifFunc struct {
	builtin.Func
}

func (f ifFunc) BuildFuncIR(pkg *ir.Package) (*ir.FuncBuiltin, error) {
	return builtin.IRFuncBuiltin[ifFunc]("If", evalIf, pkg), nil
}

func branchResultTypes(call *ir.FuncCallExpr) (resTypes []ir.Type, sawFunc bool) {
	for i := 1; i < len(call.Args) && i <= 2; i++ {
		ft, ok := ir.Underlying(call.Args[i].Type()).(*ir.FuncType)
		if !ok {
			continue
		}
		sawFunc = true
		fields := ft.Results.Fields()
		if len(fields) == 0 {
			continue
		}
		resTypes = make([]ir.Type, len(fields))
		for j, field := range fields {
			resTypes[j] = field.Type()
		}
		return resTypes, true
	}
	return nil, sawFunc
}

// Described in Go syntax, control.If has the signature:
//
//	func If[T any](pred bool, trueBranch, falseBranch func() T) T
//
// Branches returning multiple values (func() (T1, T2, ...)) are also supported.
func (f ifFunc) BuildFuncType(_ ir.TypeEval, call *ir.FuncCallExpr) (*ir.FuncType, error) {
	resTypes, sawFunc := branchResultTypes(call)
	if len(call.Args) == 3 && sawFunc && len(resTypes) == 0 {
		return nil, errors.New("control.If branches must return at least one value")
	}
	if len(resTypes) == 0 {
		resTypes = []ir.Type{ir.AnyType()}
	}
	branchType := &ir.FuncType{
		BaseType: ir.BaseType[*ast.FuncType]{Src: &ast.FuncType{Func: call.Node().Pos()}},
		Params:   builtins.Fields(call),
		Results:  builtins.Fields(call, resTypes...),
	}
	return &ir.FuncType{
		BaseType: ir.BaseType[*ast.FuncType]{Src: &ast.FuncType{Func: call.Node().Pos()}},
		Params:   builtins.Fields(call, ir.BoolType(), branchType, branchType),
		Results:  builtins.Fields(call, resTypes...),
	}, nil
}

func evalIf(env *engine.Env, call *ir.FuncCallExpr, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	// TODO(degris): support eagereval host execution.
	ev, err := cast.To[*grapheval.Ops](env.Engine())
	if err != nil {
		return nil, err
	}
	trueFn, outElts, err := grapheval.GraphFromElement(env, call, args[1], nil)
	if err != nil {
		return nil, err
	}
	falseFn, _, err := grapheval.GraphFromElement(env, call, args[2], nil)
	if err != nil {
		return nil, err
	}
	predNode, err := materialise.Element(builtin.Materialiser(env), args[0])
	if err != nil {
		return nil, err
	}
	outNodes, err := ev.Graph().If(predNode, trueFn, falseFn)
	if err != nil {
		return nil, err
	}
	return ev.ElementsFromTuple(outNodes, outElts)
}
