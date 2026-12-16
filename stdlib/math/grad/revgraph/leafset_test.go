package revgraph

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

type testFetcher struct {
	t    *testing.T
	file *ir.File
	errs *fmterr.Appender
}

func (f *testFetcher) File() *ir.File        { return f.file }
func (f *testFetcher) Err() *fmterr.Appender { return f.errs }
func (f *testFetcher) EvalExpr(x ir.Expr) (ir.Element, error) {
	f.t.Fatalf("unexpected EvalExpr")
	return nil, nil
}
func (f *testFetcher) Sub(*ir.File, map[string]ir.Element) (ir.Evaluator, error) {
	f.t.Fatalf("unexpected Sub")
	return nil, nil
}
func (f *testFetcher) Compare(x, y ir.Element) (bool, error) {
	f.t.Fatalf("unexpected Compare")
	return false, nil
}

func buildForwardGraph(t *testing.T, src, funcName string) (*Graph, *returnStmt) {
	t.Helper()
	pkg := builder.New().NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	var fn ir.Func
	if parts := strings.Split(funcName, "."); len(parts) == 2 {
		fn = ir.MethodByName(pkg.IR().Decls.TypeByName(parts[0]), parts[1])
	} else {
		fn = pkg.IR().FindFunc(funcName)
	}
	if fn == nil {
		t.Fatalf("function %s not found", funcName)
	}
	macro := &ir.Macro{MetaCore: ir.MetaCore{Src: &ast.FuncDecl{Name: &ast.Ident{Name: "Reverse"}}, FFile: fn.File()}}
	macroCall := elements.NewMacroCall(macro, fn.File(), nil)
	g, err := New(&macroCall, fn)
	if err != nil {
		t.Fatalf("revgraph.New(%s) failed: %v", funcName, err)
	}
	fetcher := &testFetcher{t: t, file: fn.File(), errs: (&fmterr.Errors{}).NewAppender(fn.File().FileSet())}
	root, ok := (&processor{Graph: g, fetcher: fetcher}).processFuncWithoutAnn()
	if !ok {
		t.Fatalf("processFuncWithoutAnn(%s) failed: %v", funcName, fetcher.errs.Errors())
	}
	out := g.newASTOut(fetcher)
	for _, s := range root.(*blockStmt).stmts {
		if ret, isRet := s.(*returnStmt); isRet {
			ret.fwdStmts = out.newStmt()
			for _, ex := range ret.exprs {
				if _, ok := buildSingleForward(ret.fwdStmts, ex); !ok {
					t.Fatalf("buildForward(%s) failed: %v", funcName, fetcher.errs.Errors())
				}
			}
			return g, ret
		}
		if !s.build(out) {
			t.Fatalf("stmt.build(%s) failed: %v", funcName, fetcher.errs.Errors())
		}
	}
	t.Fatalf("no return statement in %s", funcName)
	return nil, nil
}

func leafNames(t *testing.T, g *Graph, s leafSet) []string {
	t.Helper()
	var names []string
	for _, arr := range g.wrts.Arrays() {
		if s[arr] {
			names = append(names, strings.Join(arr.Name(), "."))
		}
	}
	if len(names) != len(s) {
		t.Fatalf("leafSet contains unknown leaves: matched %d of %d", len(names), len(s))
	}
	return names
}

func TestLeafSet(t *testing.T) {
	a, b, c := new(wrt.Array), new(wrt.Array), new(wrt.Array)
	s1 := leafSet{a: true}
	s2 := leafSet{b: true, c: true}

	if got := leafSet(nil).union(s1); !maps.Equal(got, leafSet{a: true}) {
		t.Errorf("nil.union(s1) = %v, want %v", got, leafSet{a: true})
	}
	if got := s1.union(nil); !maps.Equal(got, leafSet{a: true}) {
		t.Errorf("s1.union(nil) = %v, want %v", got, leafSet{a: true})
	}
	u := s1.union(s2)
	want := leafSet{a: true, b: true, c: true}
	if !maps.Equal(u, want) {
		t.Errorf("s1.union(s2) = %v, want %v", u, want)
	}
	if !maps.Equal(s1, leafSet{a: true}) || !maps.Equal(s2, leafSet{b: true, c: true}) {
		t.Errorf("union mutated input sets: s1=%v, s2=%v", s1, s2)
	}
	if !u.intersects(leafSet{b: true}) {
		t.Errorf("u.intersects({b}) = false, want true")
	}
	if s1.intersects(s2) {
		t.Errorf("s1.intersects(s2) = true, want false")
	}
	if u.intersects(nil) || leafSet(nil).intersects(u) {
		t.Errorf("intersects with nil = true, want false")
	}
}

func TestActiveLeaves(t *testing.T) {
	const sharedDecls = `
package testpkg

const pkgConst = float32(3.5)
type myBool bool
type Inner struct { w, b float32 }
type Outer struct { l1, l2 Inner; c float32 }
type Mixed struct { flag bool; w float32 }
type Flags struct { a, b bool }

func zeroArg() float32 { return 1.0 }
func add2(a, b float32) float32 { return a + b }
func useInner(in Inner) float32 { return in.w + in.b }
func useOuter(o Outer) float32 { return o.l1.w + o.l2.b + o.c }
func (in Inner) eval(x float32) float32 { return in.w*x + in.b }
func useMixed(m Mixed) float32 { return m.w }
func useFlags(fl Flags) float32 { return 1.0 }
func isPositive(x float32) bool { return x > 0 }
func selectFloat(cond bool, onTrue, onFalse float32) float32 { return onTrue + onFalse }
`
	tests := []struct {
		name     string
		fnDecl   string
		funcName string
		want     []string
	}{
		{name: "no_param_literal", fnDecl: `func F(x float32, o Outer) float32 { return 2.0 }`},
		{name: "no_param_package_const", fnDecl: `func F(x float32) float32 { return pkgConst }`},
		{name: "no_param_zero_arg_call", fnDecl: `func F(x float32) float32 { return zeroArg() }`},
		{name: "non_param_struct_selector", fnDecl: `func F(x, y float32) float32 { o := Outer{l1: Inner{w: x, b: y}}; return o.l1.w }`},
		{name: "struct_field", fnDecl: `func F(o Outer, x float32) float32 { return o.l2.b }`, want: []string{"o.l2.b"}},
		{name: "nested_substruct_in_call", fnDecl: `func F(o Outer, x float32) float32 { return useInner(o.l1) }`, want: []string{"o.l1.w", "o.l1.b"}},
		{name: "whole_struct_in_call", fnDecl: `func F(o Outer, x float32) float32 { return useOuter(o) }`, want: []string{"o.l1.w", "o.l1.b", "o.l2.w", "o.l2.b", "o.c"}},
		{name: "method_receiver_struct_and_arg", fnDecl: `func (in Inner) F(x, y float32) float32 { return in.eval(y) }`, funcName: "Inner.F", want: []string{"in.w", "in.b", "y"}},
		{name: "func_call_partial_args", fnDecl: `func F(x, y, z float32) float32 { return add2(x, z) }`, want: []string{"x", "z"}},
		{name: "bool_comparison", fnDecl: `func F(x, y float32) bool { return x > 0 }`},
		{name: "bool_unary_logical", fnDecl: `func F(x, y float32) bool { return !(x == y) }`},
		{name: "bool_cast", fnDecl: `func F(b bool) myBool { return myBool(b) }`},
		{name: "bool_call", fnDecl: `func F(x float32) bool { return isPositive(x) }`},
		{name: "bool_array_lit", fnDecl: `func F(b bool, x float32) [2]bool { return [2]bool{b, x > 0} }`},
		{name: "bool_param_and_field", fnDecl: `func F(b bool, m Mixed) float32 { return selectFloat(m.flag, m.w, 0) }`, want: []string{"m.w"}},
		{name: "whole_struct_excludes_bool_leaves", fnDecl: `func F(m Mixed) float32 { return useMixed(m) }`, want: []string{"m.w"}},
		{name: "all_bool_struct", fnDecl: `func F(fl Flags) float32 { return useFlags(fl) }`},
		{name: "array_lit", fnDecl: `func F(o Outer, x float32) [2]float32 { return [2]float32{o.l2.b, x} }`, want: []string{"o.l2.b", "x"}},
		{name: "reassignment_drops_old_dep", fnDecl: `func F(x, y float32) float32 { a := 2*x; a = 3*y; return a }`, want: []string{"y"}},
		{name: "composite_unary_cast_paren_struct_lit", fnDecl: `func F(x, y, z float32) float32 { a := float32(-float64(x)); return useInner(Inner{w: (a + y), b: 1}) }`, want: []string{"x", "y"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			funcName := tc.funcName
			if funcName == "" {
				funcName = "F"
			}
			g, ret := buildForwardGraph(t, sharedDecls+tc.fnDecl, funcName)
			if got := leafNames(t, g, ret.exprs[0].activeLeaves()); !slices.Equal(got, tc.want) {
				t.Errorf("activeLeaves() = %v, want %v", got, tc.want)
			}
		})
	}
}

type countingExpr struct {
	expr
	calls *int
}

func (c *countingExpr) activeLeaves() leafSet {
	*c.calls++
	return c.expr.activeLeaves()
}

func TestActiveLeavesDAGCaching(t *testing.T) {
	g, ret := buildForwardGraph(t, "package testpkg\nfunc F(x, y float32) float32 { a := x + y; b := a * a; return b + b }\n", "F")
	bAssigned := ret.exprs[0].(*binaryExpr).x.(*ident).fwd.(*assignedExpr)
	aAssigned := bAssigned.expr.(*binaryExpr).x.(*ident).fwd.(*assignedExpr)
	calls := 0
	aAssigned.expr = &countingExpr{expr: aAssigned.expr, calls: &calls}
	if got, want := leafNames(t, g, ret.exprs[0].activeLeaves()), []string{"x", "y"}; !slices.Equal(got, want) {
		t.Fatalf("activeLeaves() = %v, want %v", got, want)
	}
	_ = ret.exprs[0].activeLeaves()
	if calls != 1 {
		t.Errorf("inner expression activeLeaves() called %d times, want 1", calls)
	}
}
