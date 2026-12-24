package storepath_test

import (
	"testing"

	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/src/gx/ast"
)

type fakeKey string

func (k fakeKey) Same(other storepath.Key) bool {
	otherK, ok := other.(fakeKey)
	return ok && k == otherK
}

func newVarRoot(name string) storepath.Path {
	return storepath.NewVar(&ir.VarExpr{
		VName: &ast.Ident{Name: name},
	})
}

func TestSliceIndexSame(t *testing.T) {
	s1 := newVarRoot("S1")
	s2 := newVarRoot("S2")
	m := newVarRoot("M")

	key0 := fakeKey("0")
	key1 := fakeKey("1")
	key2 := fakeKey("2")
	keyK := fakeKey("K")

	nestedM0 := storepath.NewSliceIndex(m, nil, nil, key0, nil)
	nestedM0Other := storepath.NewSliceIndex(m, nil, nil, key0, nil)
	nestedM1 := storepath.NewSliceIndex(m, nil, nil, key1, nil)

	tests := []struct {
		name string
		a    storepath.Path
		b    storepath.Path
		want bool
	}{
		{
			name: "equal constant indices on same parent",
			a:    storepath.NewSliceIndex(s1, nil, nil, key0, nil),
			b:    storepath.NewSliceIndex(s1, nil, nil, key0, nil),
			want: true,
		},
		{
			name: "equal symbolic indices on same parent",
			a:    storepath.NewSliceIndex(s1, nil, nil, keyK, nil),
			b:    storepath.NewSliceIndex(s1, nil, nil, keyK, nil),
			want: true,
		},
		{
			name: "different indices on same parent",
			a:    storepath.NewSliceIndex(s1, nil, nil, key0, nil),
			b:    storepath.NewSliceIndex(s1, nil, nil, key1, nil),
			want: false,
		},
		{
			name: "equal indices on different parents",
			a:    storepath.NewSliceIndex(s1, nil, nil, key0, nil),
			b:    storepath.NewSliceIndex(s2, nil, nil, key0, nil),
			want: false,
		},
		{
			name: "nested equal indices M[0][1]",
			a:    storepath.NewSliceIndex(nestedM0, nil, nil, key1, nil),
			b:    storepath.NewSliceIndex(nestedM0Other, nil, nil, key1, nil),
			want: true,
		},
		{
			name: "nested different inner index M[0][1] vs M[0][2]",
			a:    storepath.NewSliceIndex(nestedM0, nil, nil, key1, nil),
			b:    storepath.NewSliceIndex(nestedM0Other, nil, nil, key2, nil),
			want: false,
		},
		{
			name: "nested different outer index M[0][1] vs M[1][1]",
			a:    storepath.NewSliceIndex(nestedM0, nil, nil, key1, nil),
			b:    storepath.NewSliceIndex(nestedM1, nil, nil, key1, nil),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Same(tc.b); got != tc.want {
				t.Errorf("a.Same(b) = %v, want %v", got, tc.want)
			}
			if got := tc.b.Same(tc.a); got != tc.want {
				t.Errorf("b.Same(a) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSliceRangeSame(t *testing.T) {
	s1 := newVarRoot("S1")
	s2 := newVarRoot("S2")

	b0 := fakeKey("0")
	b1 := fakeKey("1")
	b2 := fakeKey("2")
	b3 := fakeKey("3")

	tests := []struct {
		name string
		a    storepath.Path
		b    storepath.Path
		want bool
	}{
		{
			name: "equal low and high",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: true,
		},
		{
			name: "omitted high matches omitted high",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil),
			want: true,
		},
		{
			name: "omitted low matches omitted low",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{High: b3}}, nil),
			want: true,
		},
		{
			name: "both omitted",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{}}, nil),
			want: true,
		},
		{
			name: "equal stride",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3, Stride: b2}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3, Stride: b2}}, nil),
			want: true,
		},
		{
			name: "different low",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b2, High: b3}}, nil),
			want: false,
		},
		{
			name: "different high",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b2}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "different stride",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b2}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b3}}, nil),
			want: false,
		},
		{
			name: "omitted low vs explicit low",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b3}}, nil),
			want: false,
		},
		{
			name: "omitted high vs explicit high",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "omitted stride vs explicit stride",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1, High: b3, Stride: b2}}, nil),
			want: false,
		},
		{
			name: "different parents",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil),
			b:    storepath.NewSliceRange(s2, []storepath.SliceAxis{{Low: b1}}, nil),
			want: false,
		},
		{
			name: "index on equal ranges S[1:][0]",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil), nil, nil, b0, nil),
			want: true,
		},
		{
			name: "index on different ranges",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b1}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b2}}, nil), nil, nil, b0, nil),
			want: false,
		},
		{
			name: "index on equal strides S[::2][0]",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b2}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b2}}, nil), nil, nil, b0, nil),
			want: true,
		},
		{
			name: "index on different strides S[::2][0] vs S[::3][0]",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b2}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Stride: b3}}, nil), nil, nil, b0, nil),
			want: false,
		},
		{
			name: "equal multi-axis S[0:2][1:3]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			want: true,
		},
		{
			name: "equal multi-axis with strides S[0:2:1][1:3:2]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2, Stride: b1}, {Low: b1, High: b3, Stride: b2}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2, Stride: b1}, {Low: b1, High: b3, Stride: b2}}, nil),
			want: true,
		},
		{
			name: "mismatched inner low S[0:2][1:3] vs S[0:2][0:3]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b0, High: b3}}, nil),
			want: false,
		},
		{
			name: "mismatched inner high S[0:2][1:3] vs S[0:2][1:2]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b2}}, nil),
			want: false,
		},
		{
			name: "mismatched inner stride S[0:2][1:3:1] vs S[0:2][1:3:2]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3, Stride: b1}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3, Stride: b2}}, nil),
			want: false,
		},
		{
			name: "mismatched inner omitted vs explicit bound S[0:2][1:] vs S[0:2][1:3]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "different axis count S[0:2] vs S[0:2][1:3]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil),
			b:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "chained S[0:2][1:3] vs parenthesized (S[0:2])[1:3]",
			a:    storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "matching parenthesized (S[0:2])[1:3]",
			a:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: true,
		},
		{
			name: "mismatched parenthesized inner (S[0:2])[1:3] vs (S[0:2])[0:2]",
			a:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b0, High: b2}}, nil),
			want: false,
		},
		{
			name: "mismatched parenthesized outer (S[0:2])[1:3] vs (S[0:1])[1:3]",
			a:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			b:    storepath.NewSliceRange(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b1}}, nil), []storepath.SliceAxis{{Low: b1, High: b3}}, nil),
			want: false,
		},
		{
			name: "index on equal multi-axis S[0:2][1:3][0]",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil), nil, nil, b0, nil),
			want: true,
		},
		{
			name: "index on mismatched inner axis S[0:2][1:3][0] vs S[0:2][0:2][0]",
			a:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b1, High: b3}}, nil), nil, nil, b0, nil),
			b:    storepath.NewSliceIndex(storepath.NewSliceRange(s1, []storepath.SliceAxis{{Low: b0, High: b2}, {Low: b0, High: b2}}, nil), nil, nil, b0, nil),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Same(tc.b); got != tc.want {
				t.Errorf("a.Same(b) = %v, want %v", got, tc.want)
			}
			if got := tc.b.Same(tc.a); got != tc.want {
				t.Errorf("b.Same(a) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCrossKindPathComparisons(t *testing.T) {
	s := newVarRoot("S")
	idxPath := storepath.NewSliceIndex(s, nil, nil, fakeKey("0"), nil)
	rangePath := storepath.NewSliceRange(s, []storepath.SliceAxis{{Low: fakeKey("0")}}, nil)
	uniqPath := storepath.NewUniqueIR(nil)

	pairs := []struct {
		name string
		a    storepath.Path
		b    storepath.Path
	}{
		{name: "index vs range", a: idxPath, b: rangePath},
		{name: "index vs root", a: idxPath, b: s},
		{name: "index vs unique", a: idxPath, b: uniqPath},
		{name: "range vs root", a: rangePath, b: s},
		{name: "range vs unique", a: rangePath, b: uniqPath},
	}

	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			if tc.a.Same(tc.b) {
				t.Errorf("a.Same(b) = true, want false")
			}
			if tc.b.Same(tc.a) {
				t.Errorf("b.Same(a) = true, want false")
			}
		})
	}
}

func TestSlicePathMetadata(t *testing.T) {
	s := newVarRoot("S")
	k := newVarRoot("K")

	idx0Expr := irhelper.IntNumberAs(0, ir.IntType())
	idx1Expr := irhelper.IntNumberAs(1, ir.IntType())
	idx2Expr := irhelper.IntNumberAs(2, ir.IntType())
	kExpr := k.Expr()

	idxSrc := &ast.IndexExpr{}
	idx0Path := storepath.NewSliceIndex(s, idxSrc, idx0Expr, fakeKey("0"), ir.IntType())
	if idx0Path.Parent() != s {
		t.Errorf("idx0Path.Parent() = %v, want %v", idx0Path.Parent(), s)
	}
	if idx0Path.Store() != nil {
		t.Errorf("idx0Path.Store() = %v, want nil", idx0Path.Store())
	}
	gotIdx0, ok := idx0Path.Expr().(*ir.IndexExpr)
	if !ok {
		t.Fatalf("idx0Path.Expr() = %T, want *ir.IndexExpr", idx0Path.Expr())
	}
	if gotIdx0.Type() != ir.IntType() {
		t.Errorf("gotIdx0.Type() = %v, want %v", gotIdx0.Type(), ir.IntType())
	}
	if gotIdx0.X.SourceString(nil) != s.Expr().SourceString(nil) {
		t.Errorf("gotIdx0.X = %q, want %q", gotIdx0.X.SourceString(nil), s.Expr().SourceString(nil))
	}
	if gotIdx0.Index != idx0Expr {
		t.Errorf("gotIdx0.Index = %v, want %v", gotIdx0.Index, idx0Expr)
	}
	if got, want := idx0Path.SourceString(nil), "S[0]"; got != want {
		t.Errorf("idx0Path.SourceString(nil) = %q, want %q", got, want)
	}

	idxKPath := storepath.NewSliceIndex(s, idxSrc, kExpr, fakeKey("K"), ir.IntType())
	gotIdxK, ok := idxKPath.Expr().(*ir.IndexExpr)
	if !ok {
		t.Fatalf("idxKPath.Expr() = %T, want *ir.IndexExpr", idxKPath.Expr())
	}
	if gotIdxK.Index != kExpr {
		t.Errorf("gotIdxK.Index = %v, want %v", gotIdxK.Index, kExpr)
	}
	if got, want := idxKPath.SourceString(nil), "S[K]"; got != want {
		t.Errorf("idxKPath.SourceString(nil) = %q, want %q", got, want)
	}

	sliceSrc := &ast.SliceExpr{}
	rangeFrom1Path := storepath.NewSliceRange(s, []storepath.SliceAxis{{Src: sliceSrc, LowExpr: idx1Expr, Low: fakeKey("1")}}, ir.IntSliceType())
	if rangeFrom1Path.Parent() != s {
		t.Errorf("rangeFrom1Path.Parent() = %v, want %v", rangeFrom1Path.Parent(), s)
	}
	if rangeFrom1Path.Store() != nil {
		t.Errorf("rangeFrom1Path.Store() = %v, want nil", rangeFrom1Path.Store())
	}
	gotRangeFrom1, ok := rangeFrom1Path.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("rangeFrom1Path.Expr() = %T, want *ir.SliceExpr", rangeFrom1Path.Expr())
	}
	if gotRangeFrom1.Type() != ir.IntSliceType() {
		t.Errorf("gotRangeFrom1.Type() = %v, want %v", gotRangeFrom1.Type(), ir.IntSliceType())
	}
	if gotRangeFrom1.X.SourceString(nil) != s.Expr().SourceString(nil) {
		t.Errorf("gotRangeFrom1.X = %q, want %q", gotRangeFrom1.X.SourceString(nil), s.Expr().SourceString(nil))
	}
	if len(gotRangeFrom1.Axes) != 1 || gotRangeFrom1.Axes[0].Low != idx1Expr || gotRangeFrom1.Axes[0].High != nil || gotRangeFrom1.Axes[0].Stride != nil {
		t.Errorf("gotRangeFrom1.Axes = %+v, want single axis with Low=%v High=nil Stride=nil", gotRangeFrom1.Axes, idx1Expr)
	}
	if gotRangeFrom1.Src.Max != nil || gotRangeFrom1.Src.Slice3 {
		t.Errorf("gotRangeFrom1.Src Max=%v Slice3=%v, want nil false", gotRangeFrom1.Src.Max, gotRangeFrom1.Src.Slice3)
	}
	if gotRangeFrom1.Axes[0].Src != gotRangeFrom1.Src {
		t.Errorf("gotRangeFrom1.Axes[0].Src = %p, want fallback %p", gotRangeFrom1.Axes[0].Src, gotRangeFrom1.Src)
	}
	if got, want := rangeFrom1Path.SourceString(nil), "S[1:]"; got != want {
		t.Errorf("rangeFrom1Path.SourceString(nil) = %q, want %q", got, want)
	}

	rangeAllPath := storepath.NewSliceRange(s, []storepath.SliceAxis{{Src: sliceSrc}}, ir.IntSliceType())
	gotRangeAll, ok := rangeAllPath.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("rangeAllPath.Expr() = %T, want *ir.SliceExpr", rangeAllPath.Expr())
	}
	if len(gotRangeAll.Axes) != 1 || gotRangeAll.Axes[0].Low != nil || gotRangeAll.Axes[0].High != nil || gotRangeAll.Axes[0].Stride != nil {
		t.Errorf("gotRangeAll.Axes = %+v, want single axis with Low=nil High=nil Stride=nil", gotRangeAll.Axes)
	}
	if got, want := rangeAllPath.SourceString(nil), "S[:]"; got != want {
		t.Errorf("rangeAllPath.SourceString(nil) = %q, want %q", got, want)
	}

	rangeStridedPath := storepath.NewSliceRange(s, []storepath.SliceAxis{{Src: sliceSrc, LowExpr: idx1Expr, StrideExpr: idx2Expr, Low: fakeKey("1"), Stride: fakeKey("2")}}, ir.IntSliceType())
	gotRangeStrided, ok := rangeStridedPath.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("rangeStridedPath.Expr() = %T, want *ir.SliceExpr", rangeStridedPath.Expr())
	}
	if len(gotRangeStrided.Axes) != 1 || gotRangeStrided.Axes[0].Stride != idx2Expr {
		t.Errorf("gotRangeStrided.Axes = %+v, want single axis with Stride=%v", gotRangeStrided.Axes, idx2Expr)
	}
	if !gotRangeStrided.Src.Slice3 || gotRangeStrided.Src.Max == nil {
		t.Errorf("gotRangeStrided.Src Max=%v Slice3=%v, want non-nil true", gotRangeStrided.Src.Max, gotRangeStrided.Src.Slice3)
	}
	if got, want := rangeStridedPath.SourceString(nil), "S[1::2]"; got != want {
		t.Errorf("rangeStridedPath.SourceString(nil) = %q, want %q", got, want)
	}

	slice3Src := &ast.SliceExpr{Slice3: true}
	rangeOmittedStridePath := storepath.NewSliceRange(s, []storepath.SliceAxis{{Src: slice3Src, LowExpr: idx1Expr, Low: fakeKey("1")}}, ir.IntSliceType())
	gotRangeOmittedStride, ok := rangeOmittedStridePath.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("rangeOmittedStridePath.Expr() = %T, want *ir.SliceExpr", rangeOmittedStridePath.Expr())
	}
	if !gotRangeOmittedStride.Src.Slice3 || gotRangeOmittedStride.Src.Max != nil || gotRangeOmittedStride.Axes[0].Stride != nil {
		t.Errorf("gotRangeOmittedStride Max=%v Slice3=%v Stride=%v, want nil true nil", gotRangeOmittedStride.Src.Max, gotRangeOmittedStride.Src.Slice3, gotRangeOmittedStride.Axes[0].Stride)
	}
	if got, want := rangeOmittedStridePath.SourceString(nil), "S[1::]"; got != want {
		t.Errorf("rangeOmittedStridePath.SourceString(nil) = %q, want %q", got, want)
	}

	staleX := &ast.Ident{Name: "stale"}
	staleIdx := &ast.Ident{Name: "staleIdx"}
	staleLow := &ast.Ident{Name: "staleLow"}
	staleHigh := &ast.Ident{Name: "staleHigh"}
	staleMax := &ast.Ident{Name: "staleMax"}
	proxyIdxSrc := &ast.IndexExpr{X: staleX, Index: staleIdx}
	proxySliceSrc := &ast.SliceExpr{X: staleX, Low: staleLow, High: staleHigh, Max: staleMax}
	proxyStridedSrc := &ast.SliceExpr{X: staleX, Low: staleLow, High: staleHigh, Max: staleMax, Slice3: true}
	proxyPath := storepath.NewProxy()
	proxy := proxyPath.(*storepath.Proxy)
	proxyIdx := storepath.NewSliceIndex(proxyPath, proxyIdxSrc, idx0Expr, fakeKey("0"), ir.IntType())
	proxyRange := storepath.NewSliceRange(proxyPath, []storepath.SliceAxis{{Src: proxySliceSrc, LowExpr: idx1Expr, Low: fakeKey("1")}}, ir.IntSliceType())
	proxyStridedRange := storepath.NewSliceRange(proxyPath, []storepath.SliceAxis{{Src: proxyStridedSrc, StrideExpr: idx2Expr, Stride: fakeKey("2")}}, ir.IntSliceType())
	proxyClearedStrideRange := storepath.NewSliceRange(proxyPath, []storepath.SliceAxis{{Src: proxyStridedSrc}}, ir.IntSliceType())
	proxyExpr := newVarRoot("P").Expr()
	proxy.Set(proxyExpr, nil)
	if got := proxyIdx.Expr().(*ir.IndexExpr).X; got != proxyExpr {
		t.Errorf("proxyIdx.Expr().X = %v, want %v", got, proxyExpr)
	}
	gotProxyIdxAST, ok := proxyIdx.Expr().Expr().(*ast.IndexExpr)
	if !ok {
		t.Fatalf("proxyIdx.Expr().Expr() = %T, want *ast.IndexExpr", proxyIdx.Expr().Expr())
	}
	if gotProxyIdxAST.X != proxyExpr.Expr() {
		t.Errorf("proxyIdx.Expr().Expr().X = %v, want %v", gotProxyIdxAST.X, proxyExpr.Expr())
	}
	if gotProxyIdxAST.Index == staleIdx || gxfmt.Format(gotProxyIdxAST) != "P[0]" {
		t.Errorf("gxfmt.Format(proxyIdx.Expr().Expr()) = %q, want %q", gxfmt.Format(gotProxyIdxAST), "P[0]")
	}
	if got := proxyRange.Expr().(*ir.SliceExpr).X; got != proxyExpr {
		t.Errorf("proxyRange.Expr().X = %v, want %v", got, proxyExpr)
	}
	gotProxyRangeAST, ok := proxyRange.Expr().Expr().(*ast.SliceExpr)
	if !ok {
		t.Fatalf("proxyRange.Expr().Expr() = %T, want *ast.SliceExpr", proxyRange.Expr().Expr())
	}
	if gotProxyRangeAST.X != proxyExpr.Expr() {
		t.Errorf("proxyRange.Expr().Expr().X = %v, want %v", gotProxyRangeAST.X, proxyExpr.Expr())
	}
	if gotProxyRangeAST.Low == staleLow || gotProxyRangeAST.High != nil || gotProxyRangeAST.Max != nil || gotProxyRangeAST.Slice3 || gxfmt.Format(gotProxyRangeAST) != "P[1:]" {
		t.Errorf("gxfmt.Format(proxyRange.Expr().Expr()) = %q (Max=%v Slice3=%v), want %q (Max=nil Slice3=false)", gxfmt.Format(gotProxyRangeAST), gotProxyRangeAST.Max, gotProxyRangeAST.Slice3, "P[1:]")
	}
	gotProxyStridedAST, ok := proxyStridedRange.Expr().Expr().(*ast.SliceExpr)
	if !ok {
		t.Fatalf("proxyStridedRange.Expr().Expr() = %T, want *ast.SliceExpr", proxyStridedRange.Expr().Expr())
	}
	if gotProxyStridedAST.Max == staleMax || !gotProxyStridedAST.Slice3 || gxfmt.Format(gotProxyStridedAST) != "P[::2]" || proxyStridedRange.SourceString(nil) != "P[::2]" {
		t.Errorf("proxyStridedRange AST=%q SourceString=%q Max=%v Slice3=%v, want %q", gxfmt.Format(gotProxyStridedAST), proxyStridedRange.SourceString(nil), gotProxyStridedAST.Max, gotProxyStridedAST.Slice3, "P[::2]")
	}
	gotProxyClearedAST, ok := proxyClearedStrideRange.Expr().Expr().(*ast.SliceExpr)
	if !ok {
		t.Fatalf("proxyClearedStrideRange.Expr().Expr() = %T, want *ast.SliceExpr", proxyClearedStrideRange.Expr().Expr())
	}
	if gotProxyClearedAST.Max != nil || !gotProxyClearedAST.Slice3 || gxfmt.Format(gotProxyClearedAST) != "P[::]" || proxyClearedStrideRange.SourceString(nil) != "P[::]" {
		t.Errorf("proxyClearedStrideRange AST=%q SourceString=%q Max=%v Slice3=%v, want %q", gxfmt.Format(gotProxyClearedAST), proxyClearedStrideRange.SourceString(nil), gotProxyClearedAST.Max, gotProxyClearedAST.Slice3, "P[::]")
	}

	field := &ir.Field{Name: &ast.Ident{Name: "f"}}
	selOverIdx := storepath.NewSelect(proxyIdx, field)
	gotSelIdxAST, ok := selOverIdx.Expr().Expr().(*ast.SelectorExpr)
	if !ok {
		t.Fatalf("selOverIdx.Expr().Expr() = %T, want *ast.SelectorExpr", selOverIdx.Expr().Expr())
	}
	selIdxInner, ok := gotSelIdxAST.X.(*ast.IndexExpr)
	if !ok || selIdxInner.X != proxyExpr.Expr() {
		t.Errorf("selOverIdx.Expr().Expr().X = %#v, want *ast.IndexExpr with X=%v", gotSelIdxAST.X, proxyExpr.Expr())
	}
	if got, want := gxfmt.Format(gotSelIdxAST), "P[0].f"; got != want {
		t.Errorf("gxfmt.Format(selOverIdx.Expr().Expr()) = %q, want %q", got, want)
	}
	if got, want := selOverIdx.SourceString(nil), "P[0].f"; got != want {
		t.Errorf("selOverIdx.SourceString(nil) = %q, want %q", got, want)
	}

	selOverRange := storepath.NewSelect(proxyRange, field)
	gotSelRangeAST, ok := selOverRange.Expr().Expr().(*ast.SelectorExpr)
	if !ok {
		t.Fatalf("selOverRange.Expr().Expr() = %T, want *ast.SelectorExpr", selOverRange.Expr().Expr())
	}
	selRangeInner, ok := gotSelRangeAST.X.(*ast.SliceExpr)
	if !ok || selRangeInner.X != proxyExpr.Expr() {
		t.Errorf("selOverRange.Expr().Expr().X = %#v, want *ast.SliceExpr with X=%v", gotSelRangeAST.X, proxyExpr.Expr())
	}
	if got, want := gxfmt.Format(gotSelRangeAST), "P[1:].f"; got != want {
		t.Errorf("gxfmt.Format(selOverRange.Expr().Expr()) = %q, want %q", got, want)
	}
	if got, want := selOverRange.SourceString(nil), "P[1:].f"; got != want {
		t.Errorf("selOverRange.SourceString(nil) = %q, want %q", got, want)
	}
}

func TestMultiAxisSliceRangeExprAndFormatting(t *testing.T) {
	s := newVarRoot("S")
	idx0Expr := irhelper.IntNumberAs(0, ir.IntType())
	idx1Expr := irhelper.IntNumberAs(1, ir.IntType())
	idx2Expr := irhelper.IntNumberAs(2, ir.IntType())
	idx3Expr := irhelper.IntNumberAs(3, ir.IntType())
	slice2DType := irhelper.SliceType(ir.TypeExpr(nil, ir.IntType()), 2)

	staleX := &ast.Ident{Name: "stale"}
	staleLow := &ast.Ident{Name: "staleLow"}
	staleHigh := &ast.Ident{Name: "staleHigh"}
	staleMax := &ast.Ident{Name: "staleMax"}
	axis0Src := &ast.SliceExpr{X: staleX, Low: staleLow, High: staleHigh, Max: staleMax, Slice3: false}
	axis1Src := &ast.SliceExpr{X: staleX, Low: staleLow, High: staleHigh, Max: staleMax, Slice3: true}

	chained := storepath.NewSliceRange(s, []storepath.SliceAxis{
		{Src: axis0Src, LowExpr: idx0Expr, HighExpr: idx2Expr, Low: fakeKey("0"), High: fakeKey("2")},
		{Src: axis1Src, LowExpr: idx1Expr, HighExpr: idx3Expr, StrideExpr: idx2Expr, Low: fakeKey("1"), High: fakeKey("3"), Stride: fakeKey("2")},
	}, slice2DType)

	gotChained, ok := chained.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("chained.Expr() = %T, want *ir.SliceExpr", chained.Expr())
	}
	if gotChained.Type() != slice2DType {
		t.Errorf("gotChained.Type() = %v, want %v", gotChained.Type(), slice2DType)
	}
	if gotChained.X.SourceString(nil) != "S" {
		t.Errorf("gotChained.X = %q (%T), want %q", gotChained.X.SourceString(nil), gotChained.X, "S")
	}
	if _, isParen := gotChained.X.(*ir.ParenExpr); isParen {
		t.Errorf("gotChained.X unexpectedly wrapped in *ir.ParenExpr")
	}
	if len(gotChained.Axes) != 2 {
		t.Fatalf("len(gotChained.Axes) = %d, want 2", len(gotChained.Axes))
	}
	if gotChained.Axes[0].Src == axis0Src || gotChained.Axes[1].Src == axis1Src {
		t.Errorf("Expr() reused input AST templates instead of copying")
	}
	if gotChained.Axes[0].Src.Slice3 || gotChained.Axes[0].Src.Max != nil {
		t.Errorf("axis 0 Src Slice3=%v Max=%v, want false nil", gotChained.Axes[0].Src.Slice3, gotChained.Axes[0].Src.Max)
	}
	if !gotChained.Axes[1].Src.Slice3 || gotChained.Axes[1].Src.X != gotChained.Axes[0].Src {
		t.Errorf("axis 1 Src Slice3=%v X=%p (want %p)", gotChained.Axes[1].Src.Slice3, gotChained.Axes[1].Src.X, gotChained.Axes[0].Src)
	}
	if gotChained.Src != gotChained.Axes[1].Src {
		t.Errorf("gotChained.Src = %p, want last axis Src %p", gotChained.Src, gotChained.Axes[1].Src)
	}
	if axis0Src.X != staleX || axis0Src.Low != staleLow {
		t.Errorf("input axis0Src mutated in place")
	}
	if got, want := gxfmt.Format(gotChained.Expr()), "S[0:2][1:3:2]"; got != want {
		t.Errorf("gxfmt.Format(gotChained.Expr()) = %q, want %q", got, want)
	}
	if got, want := gxfmt.Format(gotChained.Refer(nil)), "S[0:2][1:3:2]"; got != want {
		t.Errorf("gxfmt.Format(gotChained.Refer(nil)) = %q, want %q", got, want)
	}
	if got, want := chained.SourceString(nil), "S[0:2][1:3:2]"; got != want {
		t.Errorf("chained.SourceString(nil) = %q, want %q", got, want)
	}

	perAxisSlice3 := storepath.NewSliceRange(s, []storepath.SliceAxis{
		{Src: &ast.SliceExpr{Slice3: true}, LowExpr: idx0Expr, HighExpr: idx2Expr, Low: fakeKey("0"), High: fakeKey("2")},
		{LowExpr: idx1Expr, HighExpr: idx3Expr, Low: fakeKey("1"), High: fakeKey("3")},
	}, slice2DType)
	if got, want := perAxisSlice3.SourceString(nil), "S[0:2:][1:3]"; got != want {
		t.Errorf("perAxisSlice3.SourceString(nil) = %q, want %q", got, want)
	}
	if got, want := gxfmt.Format(perAxisSlice3.Expr().Expr()), "S[0:2:][1:3]"; got != want {
		t.Errorf("gxfmt.Format(perAxisSlice3.Expr().Expr()) = %q, want %q", got, want)
	}

	innerSlice := storepath.NewSliceRange(s, []storepath.SliceAxis{
		{LowExpr: idx0Expr, HighExpr: idx2Expr, Low: fakeKey("0"), High: fakeKey("2")},
	}, slice2DType)
	outerSlice := storepath.NewSliceRange(innerSlice, []storepath.SliceAxis{
		{LowExpr: idx1Expr, HighExpr: idx3Expr, Low: fakeKey("1"), High: fakeKey("3")},
	}, slice2DType)

	gotOuter, ok := outerSlice.Expr().(*ir.SliceExpr)
	if !ok {
		t.Fatalf("outerSlice.Expr() = %T, want *ir.SliceExpr", outerSlice.Expr())
	}
	parenX, isParen := gotOuter.X.(*ir.ParenExpr)
	if !isParen {
		t.Fatalf("gotOuter.X = %T, want *ir.ParenExpr", gotOuter.X)
	}
	innerIR, isSlice := parenX.X.(*ir.SliceExpr)
	if !isSlice {
		t.Fatalf("parenX.X = %T, want *ir.SliceExpr", parenX.X)
	}
	parenAST, isASTParen := gotOuter.Src.X.(*ast.ParenExpr)
	if !isASTParen || parenAST != parenX.Src || parenAST.X != innerIR.Src {
		t.Errorf("gotOuter.Src.X = %#v, want *ast.ParenExpr wrapping innerIR.Src", gotOuter.Src.X)
	}
	if got, want := gxfmt.Format(gotOuter.Expr()), "(S[0:2])[1:3]"; got != want {
		t.Errorf("gxfmt.Format(gotOuter.Expr()) = %q, want %q", got, want)
	}
	if got, want := gxfmt.Format(gotOuter.Refer(nil)), "(S[0:2])[1:3]"; got != want {
		t.Errorf("gxfmt.Format(gotOuter.Refer(nil)) = %q, want %q", got, want)
	}
	if got, want := outerSlice.SourceString(nil), "(S[0:2])[1:3]"; got != want {
		t.Errorf("outerSlice.SourceString(nil) = %q, want %q", got, want)
	}

	outerMulti := storepath.NewSliceRange(innerSlice, []storepath.SliceAxis{
		{LowExpr: idx1Expr, HighExpr: idx3Expr, Low: fakeKey("1"), High: fakeKey("3")},
		{LowExpr: idx0Expr, HighExpr: idx1Expr, Low: fakeKey("0"), High: fakeKey("1")},
	}, slice2DType)
	if got, want := outerMulti.SourceString(nil), "(S[0:2])[1:3][0:1]"; got != want {
		t.Errorf("outerMulti.SourceString(nil) = %q, want %q", got, want)
	}
	if got, want := gxfmt.Format(outerMulti.Expr().Expr()), "(S[0:2])[1:3][0:1]"; got != want {
		t.Errorf("gxfmt.Format(outerMulti.Expr().Expr()) = %q, want %q", got, want)
	}

	nestedOuter := storepath.NewSliceRange(outerSlice, []storepath.SliceAxis{
		{LowExpr: idx0Expr, HighExpr: idx1Expr, Low: fakeKey("0"), High: fakeKey("1")},
	}, slice2DType)
	if got, want := nestedOuter.SourceString(nil), "((S[0:2])[1:3])[0:1]"; got != want {
		t.Errorf("nestedOuter.SourceString(nil) = %q, want %q", got, want)
	}
}
