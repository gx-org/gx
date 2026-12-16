package revgraph

import (
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/math/grad/special"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

func buildForwardState(t *testing.T, src, funcName string) (*Graph, *astOut, *returnStmt) {
	t.Helper()
	pkg := builder.New().NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	fn := pkg.IR().FindFunc(funcName)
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
			return g, out, ret
		}
		if !s.build(out) {
			t.Fatalf("stmt.build(%s) failed: %v", funcName, fetcher.errs.Errors())
		}
	}
	t.Fatalf("no return statement in %s", funcName)
	return nil, nil, nil
}

type unsupportedWRT struct {
	wrt.WRT
}

func termStrings(terms []*special.Expr) []string {
	out := make([]string, len(terms))
	for i, term := range terms {
		out[i] = term.String()
	}
	return out
}

func TestASTOutAllWithForwardOrder(t *testing.T) {
	t.Run("nested_multiple_targets", func(t *testing.T) {
		g, out, _ := buildForwardState(t, "package testpkg\nfunc F(x, y float32) float32 { return x + y }\n", "F")
		bckAll := out.newASTOutAll(g.wrts)
		xPath := []*ir.Field{g.fn.FuncType().Params.Fields()[0]}
		yPath := []*ir.Field{g.fn.FuncType().Params.Fields()[1]}

		ok := bckAll.withForwardOrder(2, func(outer int) bool {
			return bckAll.withForwardOrder(2, func(inner int) bool {
				// Simulate right-to-left binaryExpr children pushed in reverse order inside each leaf.
				right := special.New(&ast.Ident{Name: "r" + string(rune('0'+outer)) + string(rune('0'+inner))})
				left := special.New(&ast.Ident{Name: "l" + string(rune('0'+outer)) + string(rune('0'+inner))})
				bckAll.addParamGrad(xPath, right)
				bckAll.addParamGrad(xPath, left)
				bckAll.addParamGrad(yPath, right)
				return true
			})
		})
		if !ok {
			t.Fatalf("withForwardOrder() returned false, want true")
		}
		if got, want := bckAll.targetResult(bckAll.targets[0]).String(), "l00 + (r00 + (l01 + (r01 + (l10 + (r10 + (l11 + r11))))))"; got != want {
			t.Errorf("targetResult(x) = %q, want %q", got, want)
		}
		if got, want := bckAll.targetResult(bckAll.targets[1]).String(), "r00 + (r01 + (r10 + r11))"; got != want {
			t.Errorf("targetResult(y) = %q, want %q", got, want)
		}
	})

	t.Run("zero_one_and_short_circuit_error", func(t *testing.T) {
		g, out, _ := buildForwardState(t, "package testpkg\nfunc F(x float32) float32 { return x }\n", "F")
		bckAll := out.newASTOutAll(g.wrts)
		xPath := []*ir.Field{g.fn.FuncType().Params.Fields()[0]}

		if !bckAll.withForwardOrder(0, func(int) bool {
			t.Fatal("withForwardOrder(0) invoked callback unexpectedly")
			return false
		}) {
			t.Errorf("withForwardOrder(0) = false, want true")
		}

		if !bckAll.withForwardOrder(1, func(i int) bool {
			if i != 0 {
				t.Errorf("withForwardOrder(1) index = %d, want 0", i)
			}
			bckAll.addParamGrad(xPath, special.New(&ast.Ident{Name: "t0"}))
			return true
		}) {
			t.Errorf("withForwardOrder(1) = false, want true")
		}
		if got, want := termStrings(bckAll.targets[0].terms), []string{"t0"}; !slices.Equal(got, want) {
			t.Errorf("terms after withForwardOrder(1) = %v, want %v", got, want)
		}

		calls := 0
		if bckAll.withForwardOrder(3, func(i int) bool {
			calls++
			return i == 0
		}) {
			t.Errorf("withForwardOrder(3) with failing callback = true, want false")
		}
		if calls != 2 {
			t.Errorf("withForwardOrder(3) callback calls after failure = %d, want 2", calls)
		}
	})

	t.Run("nested_literals_preserve_forward_order_and_stmts", func(t *testing.T) {
		g, out, ret := buildForwardState(t, `
package testpkg
type Pair struct { a, b float32 }
func F(x float32) ([2][2]float32, Pair) {
	return [2][2]float32{{1*x, 2*x}, {3*x, 4*x}}, Pair{a: 5*x, b: 6*x}
}
`, "F")
		bckAll := out.newASTOutAll(g.wrts)
		if !ret.buildSweep(out, bckAll) {
			t.Fatalf("buildSweep() failed: %v", out.err().Errors())
		}
		wantStmts := strings.Join([]string{
			"bck1y := 2 * res[0][1]",
			"bck2y := 3 * res[1][0]",
			"bck3y := 4 * res[1][1]",
			"bck4y := 5 * res1.a",
			"bck5y := 6 * res1.b",
			"",
		}, "\n")
		if got := bckAll.String(); got != wantStmts {
			t.Errorf("bckAll.String() =\n%s\nwant:\n%s", got, wantStmts)
		}
		gotRes, ok := ret.buildTargetResult(out, bckAll, bckAll.targets[0])
		if !ok {
			t.Fatalf("buildTargetResult() failed: %v", out.err().Errors())
		}
		wantRes := "res[0][0] + (bck1y + (bck2y + (bck3y + (bck4y + bck5y))))"
		if got := gotRes.String(); got != wantRes {
			t.Errorf("targetResult(x) = %q, want %q", got, wantRes)
		}
	})
}

func TestASTOutAllAddParamGradAndTargetResult(t *testing.T) {
	src := `
package testpkg
type S struct {
	flag bool
	w    float32
}
func F(x float32, b bool, flags [2]bool, s S) float32 {
	return x + s.w
}
`
	g, out, _ := buildForwardState(t, src, "F")
	params := g.fn.FuncType().Params.Fields()
	xPath := []*ir.Field{params[0]}
	bPath := []*ir.Field{params[1]}
	flagsPath := []*ir.Field{params[2]}
	sPath := []*ir.Field{params[3]}
	unknownPath := []*ir.Field{&ir.Field{Name: &ast.Ident{Name: "other"}}}

	bckAll := out.newASTOutAll(g.wrts)

	// Zero and nil gradients are ignored.
	bckAll.addParamGrad(xPath, nil)
	bckAll.addParamGrad(xPath, special.ZeroExpr())
	bckAll.addParamGrad(unknownPath, special.New(&ast.Ident{Name: "ignored"}))
	if len(bckAll.targets[0].terms) != 0 {
		t.Fatalf("expected 0 terms after nil/zero/unknown grads, got %d", len(bckAll.targets[0].terms))
	}

	// Single paren-wrapped term on *wrt.Array is unwrapped by targetResult.
	bckAll.addParamGrad(xPath, special.Paren(special.New(&ast.BinaryExpr{
		Op: token.ADD,
		X:  &ast.Ident{Name: "a"},
		Y:  &ast.Ident{Name: "b"},
	})))
	if got, want := bckAll.targetResult(bckAll.targets[0]).String(), "a + b"; got != want {
		t.Errorf("targetResult(x) = %q, want %q", got, want)
	}

	// Bool scalar and bool array return typed zeros even if whole or terms are populated.
	bckAll.targets[1].whole = special.New(&ast.Ident{Name: "ignoredBool"})
	bckAll.targets[2].whole = special.New(&ast.Ident{Name: "ignoredBoolArr"})
	bckAll.addParamGrad(bPath, special.New(&ast.Ident{Name: "ignoredGrad"}))
	bckAll.addParamGrad(flagsPath, special.New(&ast.Ident{Name: "ignoredArrGrad"}))
	if got, want := bckAll.targetResult(bckAll.targets[1]).String(), "false"; got != want {
		t.Errorf("targetResult(bool) = %q, want %q", got, want)
	}
	if got, want := bckAll.targetResult(bckAll.targets[2]).String(), "[2]bool(false)"; got != want {
		t.Errorf("targetResult([2]bool) = %q, want %q", got, want)
	}

	// Struct target combines whole and reversed terms symbolically so field selection works.
	bckAll.targets[3].whole = special.New(&ast.Ident{Name: "sWhole"})
	bckAll.addParamGrad(sPath, special.New(&ast.Ident{Name: "sSecond"}))
	bckAll.addParamGrad(sPath, special.New(&ast.Ident{Name: "sFirst"}))
	sResult := bckAll.targetResult(bckAll.targets[3])
	if got, want := sResult.Select(&ast.Ident{Name: "w"}).String(), "sWhole.w + (sFirst.w + sSecond.w)"; got != want {
		t.Errorf("struct targetResult.Select(w) = %q, want %q", got, want)
	}
	if got, want := sResult.Select(&ast.Ident{Name: "flag"}).String(), "false"; got != want {
		t.Errorf("struct targetResult.Select(flag) = %q, want %q", got, want)
	}
}

func TestASTOutAllMultiTargetSweep(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		wantStmts []string
		wantGrads []string
	}{
		{
			name: "shared_intermediate_and_unused_bool",
			src: `
package testpkg
type S struct {
	active bool
	w      float32
}
func F(x, y, unused float32, flag bool, s S) float32 {
	z := x * y
	return z*z + x + s.w
}
`,
			wantStmts: []string{
				"bck1y := z * res",
				"bck1x := res * z",
				"bckz := bck1x + bck1y",
				"bck0y := x * bckz",
				"bck0x := bckz * y",
			},
			wantGrads: []string{
				"bck0x + res",
				"bck0y",
				"0",
				"false",
				"S{active: false, w: res}",
			},
		},
		{
			name: "multi_return_forward_order",
			src: `
package testpkg
func F(x, y float32) (float32, float32) {
	z := x * y
	return z + x, z - y
}
`,
			wantStmts: []string{
				"bck2y := -res1",
				"bckz := res1 + res",
				"bck0y := x * bckz",
				"bck0x := bckz * y",
			},
			wantGrads: []string{
				"bck0x + res",
				"bck0y + bck2y",
			},
		},
		{
			name: "func_call_inactive_arg_nil_cotangent",
			src: `
package testpkg
func g(a, b float32) float32 {
	return a + b
}
func F(x float32, unused float32) float32 {
	return g(x, 2.0)
}
`,
			wantStmts: []string{
				"bck0a := gVJPa(res)",
			},
			wantGrads: []string{
				"bck0a",
				"0",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g, out, ret := buildForwardState(t, tc.src, "F")
			bckAll := out.newASTOutAll(g.wrts)
			if !ret.buildSweep(out, bckAll) {
				t.Fatalf("buildSweep() failed: %v", out.err().Errors())
			}
			wantStmts := strings.Join(tc.wantStmts, "\n")
			if wantStmts != "" {
				wantStmts += "\n"
			}
			if got := bckAll.String(); got != wantStmts {
				t.Errorf("bckAll.String() =\n%s\nwant:\n%s", got, wantStmts)
			}
			gotGrads := make([]string, len(bckAll.targets))
			for i, target := range bckAll.targets {
				res, ok := ret.buildTargetResult(out, bckAll, target)
				if !ok {
					t.Fatalf("buildTargetResult(%d) failed: %v", i, out.err().Errors())
				}
				gotGrads[i] = res.String()
			}
			if !slices.Equal(gotGrads, tc.wantGrads) {
				t.Errorf("targetResults = %#v, want %#v", gotGrads, tc.wantGrads)
			}
		})
	}
}

func TestASTOutAllExactFieldMatching(t *testing.T) {
	src := `
package testpkg
type Inner struct { w, b float32; flag bool }
type Outer struct { in Inner; c float32 }
func useOuter(o Outer) float32 { return o.in.w + o.c }
func useInner(in Inner) float32 { return in.w + in.b }
func F(o Outer) float32 {
	return useOuter(o) + useInner(o.in) + o.in.w
}
`
	g, out, ret := buildForwardState(t, src, "F")
	bckAll := out.newASTOutAll(g.wrts)
	wrtOuter := bckAll.targets[0].wrt.(*wrt.Struct)
	inField := wrtOuter.Fields()[0]
	outIn, err := bckAll.newFromField(wrtOuter, special.New(&ast.Ident{Name: "bck0o"}), inField)
	if err != nil {
		t.Fatalf("newFromField(in) failed: %v", err)
	}
	wrtIn := outIn.targets[0].wrt.(*wrt.Struct)
	wField := wrtIn.Fields()[0]
	outW, err := outIn.newFromField(wrtIn, special.New(&ast.Ident{Name: "bck1in"}), wField)
	if err != nil {
		t.Fatalf("newFromField(w) failed: %v", err)
	}

	// Return tree is (useOuter(o) + useInner(o.in)) + o.in.w
	sumLeft := ret.exprs[0].(*binaryExpr).x.(*binaryExpr)
	callOuter := sumLeft.x
	callInner := sumLeft.y
	leafW := ret.exprs[0].(*binaryExpr).y

	if outW.dependsOn(callOuter) {
		t.Errorf("outW.dependsOn(useOuter(o)) = true, want false (exact-path match only)")
	}
	if outW.dependsOn(callInner) {
		t.Errorf("outW.dependsOn(useInner(o.in)) = true, want false (exact-path match only)")
	}
	if !outW.dependsOn(leafW) {
		t.Errorf("outW.dependsOn(o.in.w) = false, want true")
	}
	if !outIn.dependsOn(callInner) || outIn.dependsOn(callOuter) || outIn.dependsOn(leafW) {
		t.Errorf("outIn.dependsOn unexpected: callInner=%v callOuter=%v leafW=%v",
			outIn.dependsOn(callInner), outIn.dependsOn(callOuter), outIn.dependsOn(leafW))
	}
}

func TestBuildTargetResultUnsupportedWRT(t *testing.T) {
	g, out, ret := buildForwardState(t, "package testpkg\nfunc F(x float32) float32 { return x }\n", "F")
	bckAll := out.newASTOutAll([]wrt.WRT{unsupportedWRT{WRT: g.wrts[0]}})
	if _, ok := ret.buildTargetResult(out, bckAll, bckAll.targets[0]); ok {
		t.Fatalf("buildTargetResult(unsupportedWRT) = true, want false")
	}
	if errs := out.err().Errors().String(); !strings.Contains(errs, "not supported") {
		t.Errorf("expected internal error mentioning 'not supported', got %q", errs)
	}
}
