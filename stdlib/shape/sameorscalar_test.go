package shape_test

import (
	"strings"
	"testing"

	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib"
)

type testEvaluator struct {
	file *ir.File
}

func (e testEvaluator) File() *ir.File                      { return e.file }
func (testEvaluator) EvalExpr(ir.Expr) (ir.Element, error) { return nil, undef.Err() }
func (e testEvaluator) Sub(*ir.File, map[string]ir.Element) (ir.Evaluator, error) {
	return e, nil
}

type unknownShaper struct {
	sh shapes.Shape
}

func (unknownShaper) Type() ir.Type                      { return ir.UnknownType() }
func (u unknownShaper) EvalShape() (shapes.Shape, error) { return u.sh, nil }

type underWrapper struct {
	ir.Element
}

func (u underWrapper) Under() (ir.Element, error) { return u.Element, nil }

type tupleUndef struct{}

func (tupleUndef) Type() ir.Type { return &ir.TupleType{} }

func intSlice(t *testing.T, dims ...int) *elements.Slice {
	t.Helper()
	elts := make([]ir.Element, len(dims))
	for i, d := range dims {
		var err error
		elts[i], err = numbers.NewConstant(ir.IntType(), d)
		if err != nil {
			t.Fatalf("numbers.NewConstant(%d): %v", d, err)
		}
	}
	s, err := elements.NewSlice(ir.IntSliceType(), elts)
	if err != nil {
		t.Fatalf("elements.NewSlice(%v): %v", dims, err)
	}
	return s
}

func unknownSlice(t *testing.T, elts ...ir.Element) *elements.Slice {
	t.Helper()
	s, err := elements.NewSlice(ir.IntSliceType(), elts)
	if err != nil {
		t.Fatalf("elements.NewSlice(unknown): %v", err)
	}
	return s
}

func TestSameOrScalarUnknownShapes(t *testing.T) {
	pkg, err := builder.New(stdlib.Importer()).Build("shape")
	if err != nil {
		t.Fatalf("builder.Build(shape): %v", err)
	}
	fn, ok := pkg.IR().FindFunc("SameOrScalar").(*ir.FuncBuiltin)
	if !ok {
		t.Fatalf("SameOrScalar is %T, want *ir.FuncBuiltin", pkg.IR().FindFunc("SameOrScalar"))
	}
	sameOrScalar, ok := fn.Impl.Implementation().(elements.FuncBuiltin)
	if !ok {
		t.Fatalf("SameOrScalar impl is %T, want elements.FuncBuiltin", fn.Impl.Implementation())
	}

	env := engine.NewEnv(nil, nil, func(*engine.Env) ir.Evaluator {
		return testEvaluator{file: fn.File()}
	}, nil)
	call := &ir.FuncCallExpr{Src: &ast.CallExpr{}}

	scalar := intSlice(t)
	s2 := intSlice(t, 2)
	s23 := intSlice(t, 2, 3)
	dynRank := unknownSlice(t, elements.Unknown())
	tupleDynRank := unknownSlice(t, tupleUndef{})
	unknownRank0 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 0)})
	unknownRank2 := unknownSlice(t, unknownShaper{sh: shapes.Make(dtypes.Int32, 2)})

	cases := []struct {
		name      string
		args      []ir.Element
		want      ir.Element
		wantUndef bool
		wantErr   string
	}{
		{
			name: "concrete_vs_dynamic_rank",
			args: []ir.Element{s2, dynRank},
			want: s2,
		},
		{
			name: "dynamic_rank_vs_concrete",
			args: []ir.Element{dynRank, s2},
			want: s2,
		},
		{
			name: "dynamic_rank_vs_scalar",
			args: []ir.Element{dynRank, scalar},
			want: dynRank,
		},
		{
			name: "scalar_vs_unknown_scalar",
			args: []ir.Element{scalar, unknownRank0},
			want: scalar,
		},
		{
			name: "unknown_scalar_vs_scalar",
			args: []ir.Element{unknownRank0, scalar},
			want: scalar,
		},
		{
			name: "dynamic_rank_vs_unknown_known_rank",
			args: []ir.Element{dynRank, unknownRank2},
			want: unknownRank2,
		},
		{
			name: "unknown_known_rank_vs_dynamic_rank",
			args: []ir.Element{unknownRank2, dynRank},
			want: unknownRank2,
		},
		{
			name: "unknown_known_rank_vs_concrete",
			args: []ir.Element{unknownRank2, s23},
			want: s23,
		},
		{
			name: "concrete_vs_unknown_known_rank",
			args: []ir.Element{s23, unknownRank2},
			want: s23,
		},
		{
			name:    "unknown_known_rank_mismatch",
			args:    []ir.Element{unknownRank2, s2},
			wantErr: "cannot use array of shape rank 2 as scalar or array of shape []int{2} (expect same shape)",
		},
		{
			name:      "undef_vs_concrete",
			args:      []ir.Element{elements.Unknown(), s2},
			wantUndef: true,
		},
		{
			name:    "undef_with_mismatched_concretes",
			args:    []ir.Element{elements.Unknown(), s2, s23},
			wantErr: "cannot use array of shape []int{2} as scalar or array of shape []int{2, 3} (expect same shape)",
		},
		{
			name: "wrapped_concrete_unwrapped",
			args: []ir.Element{underWrapper{s2}},
			want: s2,
		},
		{
			name: "single_undef_preserved",
			args: []ir.Element{elements.Unknown()},
			want: elements.Unknown(),
		},
		{
			name: "concrete_dynamic_rank_outranks_unknown_known_rank",
			args: []ir.Element{unknownRank2, tupleDynRank},
			want: tupleDynRank,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			varargs, err := elements.NewSlice(ir.IntSliceType(), tc.args)
			if err != nil {
				t.Fatalf("elements.NewSlice(varargs): %v", err)
			}
			got, err := sameOrScalar(env, call, nil, nil, nil, []ir.Element{varargs})
			if tc.wantUndef {
				if !undef.Is(err) {
					t.Fatalf("sameOrScalar() = (%v, %v), want undef", got, err)
				}
				return
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("sameOrScalar() = (%v, %v), want error containing %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("sameOrScalar() unexpected error: %v", err)
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("sameOrScalar() = %v, want [%v]", got, tc.want)
			}
		})
	}
}
