package generics_test

import (
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir/generics"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
)

type outerBinding struct {
	param string
	outer string
}

func funcValExpr(t *testing.T, pkg *builder.IncrementalPackage, name string) *ir.FuncValExpr {
	t.Helper()
	fn := pkg.IR().FindFunc(name)
	if fn == nil {
		t.Fatalf("function %q not found", name)
	}
	return ir.NewFuncValExpr(&ir.Ident{Src: fn.NameDef(), Stor: fn}, fn)
}

func paramArgExpr(t *testing.T, fn *ir.FuncValExpr, name string) ir.Expr {
	t.Helper()
	field := fn.FuncType().Params.FindField(name)
	if field == nil {
		t.Fatalf("parameter %q not found", name)
	}
	return irhelper.Ident(field.Storage())
}

func specialiseFromOuter(t *testing.T, pkg *builder.IncrementalPackage, fn, outer *ir.FuncValExpr, bindings ...outerBinding) *ir.FuncValExpr {
	t.Helper()
	fetcher, err := pkg.Fetcher()
	if err != nil {
		t.Fatal(err)
	}
	genFields := fn.FuncType().Generics().Fields
	outerFields := outer.FuncType().Generics().Fields
	vals := make([]ir.GenericValue, genFields.Len())
	for _, b := range bindings {
		pField := genFields.FindField(b.param)
		if pField == nil {
			t.Fatalf("generic parameter %q not found", b.param)
		}
		oField := outerFields.FindField(b.outer)
		if oField == nil {
			t.Fatalf("outer generic parameter %q not found", b.outer)
		}
		p := ir.NewGenericNonTypeParam(pField)
		o := ir.NewGenericNonTypeParam(oField)
		vals[pField.Pos] = ir.NewNonTypeGenericValue(p, irhelper.Ident(o))
	}
	spec, ok := generics.SpecialiseParams(fetcher, fn, fn, vals)
	if !ok {
		t.Fatalf("SpecialiseParams failed: %v", fetcher.Err().Errors().ToError())
	}
	return spec
}

func TestRankUnify(t *testing.T) {
	const src = `package test
func F[S []int, N int](x [S...][N]float32) [S...][N]float32 { return x }
func FLeadingConst[S []int, N int](x [2][S...][N]float32) [2][S...][N]float32 { return x }
func FTwoUnpacks[A, B []int](x [A...][B...]float32) [A...][B...]float32 { return x }
func Outer[OuterA, OuterB []int](a [OuterA...][4]float32, b [OuterA...][OuterB...]float32) int { return 0 }
`
	pkg := builder.New().NewIncrementalPackage("test")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build failed: %v", err)
	}
	fnF := funcValExpr(t, pkg, "F")
	fnTwo := funcValExpr(t, pkg, "FTwoUnpacks")
	fnOuter := funcValExpr(t, pkg, "Outer")
	argA := paramArgExpr(t, fnOuter, "a")
	argB := paramArgExpr(t, fnOuter, "b")
	arg2x3, err := pkg.BuildExpr("[2][3]float32{}")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		fn      *ir.FuncValExpr
		arg     ir.Expr
		wantSig string
		wantErr string
	}{
		{
			name:    "outer_slice_with_trailing_inferred",
			fn:      specialiseFromOuter(t, pkg, fnF, fnOuter, outerBinding{"S", "OuterA"}),
			arg:     argA,
			wantSig: "func[OuterA][4](x [OuterA...][4]float32) [OuterA...][4]float32",
		},
		{
			name:    "explicit_two_unpacks_deferred",
			fn:      specialiseFromOuter(t, pkg, fnTwo, fnOuter, outerBinding{"A", "OuterA"}, outerBinding{"B", "OuterB"}),
			arg:     argB,
			wantSig: "func[OuterA][OuterB](x [OuterA...][OuterB...]float32) [OuterA...][OuterB...]float32",
		},
		{
			name:    "partial_two_unpacks_rejected",
			fn:      specialiseFromOuter(t, pkg, fnTwo, fnOuter, outerBinding{"A", "OuterA"}),
			arg:     arg2x3,
			wantErr: "cannot unify rank [OuterA...][B...]: multiple slice unpack axes are not supported",
		},
		{
			name:    "leading_const_rejects_unpack",
			fn:      funcValExpr(t, pkg, "FLeadingConst"),
			arg:     argA,
			wantErr: "cannot infer single axis [2] from slice unpack [OuterA...]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fetcher, err := pkg.Fetcher()
			if err != nil {
				t.Fatal(err)
			}
			got, ok := generics.Infer(fetcher, tc.fn, []ir.Expr{tc.arg})
			inferErr := fetcher.Err().Errors().ToError()
			if tc.wantErr != "" {
				if ok || inferErr == nil || !strings.Contains(inferErr.Error(), tc.wantErr) {
					t.Fatalf("got ok=%v err=%v, want error containing %q", ok, inferErr, tc.wantErr)
				}
				return
			}
			if !ok || inferErr != nil {
				t.Fatalf("generics.Infer failed: ok=%v err=%v", ok, inferErr)
			}
			if gotSig := got.FuncType().SourceString(nil); gotSig != tc.wantSig {
				t.Errorf("got signature %q, want %q", gotSig, tc.wantSig)
			}
		})
	}
}
