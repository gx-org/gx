package interp_test

import (
	"strings"
	"testing"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestEvalFuncLit(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

func CallZeroResultEmpty(x int32) int32 {
	fn := func(v int32) {}
	fn(x)
	return x
}

func CallZeroResultNakedReturn(x int32) int32 {
	fn := func(v int32) { return }
	fn(x)
	return x
}

func CallNamedResultNakedReturn(x int32) int32 {
	fn := func(v int32) (res int32) {
		res = v
		return
	}
	return fn(x)
}
`); err != nil {
		t.Fatalf("pkg.Build() unexpected error: %v", err)
	}

	rtm, err := backend.New(bld)
	if err != nil {
		t.Fatalf("backend.New() unexpected error: %v", err)
	}
	t.Cleanup(rtm.Backend().Finalize)

	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("rtm.Device(0) unexpected error: %v", err)
	}

	arg, err := hostio.AtomIntegerValue(ir.Int32Type(), int32(42))
	if err != nil {
		t.Fatalf("AtomIntegerValue() unexpected error: %v", err)
	}

	for _, funcName := range []string{
		"CallZeroResultEmpty",
		"CallZeroResultNakedReturn",
		"CallNamedResultNakedReturn",
	} {
		t.Run(funcName, func(t *testing.T) {
			fn := pkg.IR().FindFunc(funcName).(*ir.FuncDecl)
			outs, err := grapheval.TraceAndRun(dev, fn, nil, []hostio.Value{arg}, nil, nil)
			if err != nil {
				t.Fatalf("grapheval.TraceAndRun(%s) unexpected error: %v", funcName, err)
			}
			if len(outs) != 1 {
				t.Fatalf("len(outs) = %d, want 1", len(outs))
			}
			hostOut, ok := outs[0].(*hostio.HostArray)
			if !ok {
				t.Fatalf("outs[0] = %T, want *hostio.HostArray", outs[0])
			}
			got, err := hostio.ToAtom[int32](hostOut)
			if err != nil {
				t.Fatalf("hostio.ToAtom[int32]() unexpected error: %v", err)
			}
			if got != 42 {
				t.Errorf("%s() = %d, want 42", funcName, got)
			}
		})
	}
}

func buildTestInterp(t *testing.T, src string) (*ir.Package, *interp.Base, *engine.Env) {
	t.Helper()
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build() unexpected error: %v", err)
	}
	reg := compeval.NewRegistry(bld, interp.Runners())
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New() unexpected error: %v", err)
	}
	irPkg := pkg.IR()
	fitp, err := itp.ForFile(irPkg.File(""))
	if err != nil {
		t.Fatalf("itp.ForFile() unexpected error: %v", err)
	}
	return irPkg, itp, fitp.Env()
}

func evalNoArgFunc(t *testing.T, itp *interp.Base, pkg *ir.Package, name string) (ir.Element, *ir.FuncDecl) {
	t.Helper()
	decl := pkg.FindFunc(name).(*ir.FuncDecl)
	outs, err := itp.EvalFunc(nil, decl, nil, nil)
	if err != nil {
		t.Fatalf("EvalFunc(%s) unexpected error: %v", name, err)
	}
	if len(outs) != 1 {
		t.Fatalf("len(outs) for %s = %d, want 1", name, len(outs))
	}
	return outs[0], decl
}

func newInt32Element(t *testing.T, env *engine.Env, val int32) ir.Element {
	t.Helper()
	cst, err := numbers.NewConstant(ir.Int32Type(), val)
	if err != nil {
		t.Fatalf("numbers.NewConstant(%d) unexpected error: %v", val, err)
	}
	el, err := env.Engine().ElementFromHostValue(env.ExprEval(), cst)
	if err != nil {
		t.Fatalf("ElementFromHostValue(%d) unexpected error: %v", val, err)
	}
	return el
}

func boxFieldValue(t *testing.T, el ir.Element) int {
	t.Helper()
	named, ok := el.(*elements.NamedType)
	if !ok {
		t.Fatalf("box element = %T, want *elements.NamedType", el)
	}
	strct, ok := named.Underlying().(*elements.Struct)
	if !ok {
		t.Fatalf("box underlying = %T, want *elements.Struct", named.Underlying())
	}
	got, err := elements.IntFromElement(strct.FieldValue("v"))
	if err != nil {
		t.Fatalf("IntFromElement(box.v) unexpected error: %v", err)
	}
	return got
}

func TestFuncLitLitAndCapturedValue(t *testing.T) {
	pkg, itp, _ := buildTestInterp(t, `package testpkg

func MakeClosure() func(x int32) int32 {
	a := int32(10)
	b := int32(20)
	return func(x int32) int32 {
		return a + b + x
	}
}
`)
	out, makeDecl := evalNoArgFunc(t, itp, pkg, "MakeClosure")
	litFn, ok := out.(interp.FuncLit)
	if !ok {
		t.Fatalf("MakeClosure() = %T, want interp.FuncLit", out)
	}

	retStmt := makeDecl.Body.List[len(makeDecl.Body.List)-1].(*ir.ReturnStmt)
	retExpr := retStmt.Results[0]
	if fv, isFV := retExpr.(*ir.FuncValExpr); isFV {
		retExpr = fv.X()
	}
	wantLit, ok := retExpr.(*ir.FuncLit)
	if !ok {
		t.Fatalf("return expression = %T, want *ir.FuncLit", retExpr)
	}
	if gotLit := litFn.Lit(); gotLit != wantLit {
		t.Errorf("litFn.Lit() = %p, want %p", gotLit, wantLit)
	}

	t.Run("present_captures", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			want int
		}{
			{name: "a", want: 10},
			{name: "b", want: 20},
		} {
			el, err := litFn.CapturedValue(&ast.Ident{Name: tc.name})
			if err != nil {
				t.Fatalf("CapturedValue(%q) unexpected error: %v", tc.name, err)
			}
			got, err := elements.IntFromElement(el)
			if err != nil {
				t.Fatalf("IntFromElement(%q) unexpected error: %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("CapturedValue(%q) = %d, want %d", tc.name, got, tc.want)
			}
		}
	})

	t.Run("undefined_ident", func(t *testing.T) {
		el, err := litFn.CapturedValue(&ast.Ident{Name: "missing"})
		if err == nil || !strings.Contains(err.Error(), "undefined: missing") {
			t.Errorf("CapturedValue(%q) = (%v, %v), want error containing %q", "missing", el, err, "undefined: missing")
		}
	})
}

func TestFuncLitCallWithCapturesIsolation(t *testing.T) {
	pkg, itp, env := buildTestInterp(t, `package testpkg

func MakeClosure() func(x int32) int32 {
	a := int32(10)
	b := int32(20)
	return func(x int32) int32 {
		a = a + x
		return a + b
	}
}
`)
	out, _ := evalNoArgFunc(t, itp, pkg, "MakeClosure")
	litFn := out.(interp.FuncLit)
	aIdent := &ast.Ident{Name: "a"}
	bIdent := &ast.Ident{Name: "b"}

	calls := []struct {
		name     string
		arg      int32
		captures []interp.CapturedValue
		want     int
	}{
		{
			name: "all_captures_rebound",
			arg:  5,
			captures: []interp.CapturedValue{
				{Ident: aIdent, Value: newInt32Element(t, env, 100)},
				{Ident: bIdent, Value: newInt32Element(t, env, 200)},
			},
			want: 305, // (100 + 5) + 200
		},
		{
			name: "partial_captures_rebound",
			arg:  7,
			captures: []interp.CapturedValue{
				{Ident: aIdent, Value: newInt32Element(t, env, 1000)},
			},
			want: 1027, // (1000 + 7) + 20
		},
		{
			name:     "no_capture_overrides",
			arg:      3,
			captures: nil,
			want:     33, // (10 + 3) + 20
		},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			outs, err := litFn.CallWithCaptures(env, []ir.Element{newInt32Element(t, env, tc.arg)}, tc.captures)
			if err != nil {
				t.Fatalf("CallWithCaptures() unexpected error: %v", err)
			}
			if len(outs) != 1 {
				t.Fatalf("len(outs) = %d, want 1", len(outs))
			}
			got, err := elements.IntFromElement(outs[0])
			if err != nil {
				t.Fatalf("IntFromElement(outs[0]) unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("CallWithCaptures() = %d, want %d", got, tc.want)
			}

			for _, wantCap := range []struct {
				ident *ast.Ident
				want  int
			}{
				{ident: aIdent, want: 10},
				{ident: bIdent, want: 20},
			} {
				gotEl, err := litFn.CapturedValue(wantCap.ident)
				if err != nil {
					t.Fatalf("CapturedValue(%q) unexpected error: %v", wantCap.ident.Name, err)
				}
				gotVal, err := elements.IntFromElement(gotEl)
				if err != nil {
					t.Fatalf("IntFromElement(%q) unexpected error: %v", wantCap.ident.Name, err)
				}
				if gotVal != wantCap.want {
					t.Errorf("CapturedValue(%q) after CallWithCaptures = %d, want %d", wantCap.ident.Name, gotVal, wantCap.want)
				}
			}
		})
	}
}

func TestFuncLitCallWithCapturesCopiesCapture(t *testing.T) {
	pkg, itp, env := buildTestInterp(t, `package testpkg

type box struct {
	v int32
}

func MakeBoxClosure() func(x int32) int32 {
	c := box{v: 30}
	return func(x int32) int32 {
		c.v = c.v + x
		return c.v
	}
}

func MakeBox300() box {
	return box{v: 300}
}
`)
	out, _ := evalNoArgFunc(t, itp, pkg, "MakeBoxClosure")
	litFn := out.(interp.FuncLit)
	reboundBox, _ := evalNoArgFunc(t, itp, pkg, "MakeBox300")
	cIdent := &ast.Ident{Name: "c"}

	for _, tc := range []struct {
		name string
		arg  int32
		want int
	}{
		{name: "first_call", arg: 5, want: 305},
		{name: "second_call", arg: 7, want: 307},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outs, err := litFn.CallWithCaptures(
				env,
				[]ir.Element{newInt32Element(t, env, tc.arg)},
				[]interp.CapturedValue{{Ident: cIdent, Value: reboundBox}},
			)
			if err != nil {
				t.Fatalf("CallWithCaptures() unexpected error: %v", err)
			}
			if len(outs) != 1 {
				t.Fatalf("len(outs) = %d, want 1", len(outs))
			}
			got, err := elements.IntFromElement(outs[0])
			if err != nil {
				t.Fatalf("IntFromElement(outs[0]) unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("CallWithCaptures(%d) = %d, want %d", tc.arg, got, tc.want)
			}
			if gotBoxV := boxFieldValue(t, reboundBox); gotBoxV != 300 {
				t.Errorf("reboundBox.v after CallWithCaptures = %d, want 300", gotBoxV)
			}
			gotCEl, err := litFn.CapturedValue(cIdent)
			if err != nil {
				t.Fatalf("CapturedValue(%q) unexpected error: %v", cIdent.Name, err)
			}
			if gotCV := boxFieldValue(t, gotCEl); gotCV != 30 {
				t.Errorf("CapturedValue(%q).v after CallWithCaptures = %d, want 30", cIdent.Name, gotCV)
			}
		})
	}
}
