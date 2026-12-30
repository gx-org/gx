package proxies_test

import (
	"errors"
	"testing"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/golang/binder/gobindings/core/proxies"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/grapheval"
)

func TestBuild(t *testing.T) {
	bld := builder.New()
	fe, err := grapheval.New(gxtest.NewDevice(t, bld), "test", nil)
	if err != nil {
		t.Fatalf("grapheval.New() failed: %v", err)
	}
	args := []hostio.Value{types.Int(2).Bridge().GXValue()}
	for _, tc := range []struct {
		name, src string
		wantSlice bool
	}{
		{"direct", "package testpkg\nfunc F[N int](xs [][N]float32) [N]float32 { return xs[0] }", true},
		{"named", "package testpkg\ntype S [][2]float32\nfunc F[N int](xs S) [2]float32 { return xs[0] }", true},
		{"struct", "package testpkg\ntype B[N int] struct { Xs [][N]float32 }\nfunc F[N int](b B[N]) [N]float32 { return b.Xs[0] }", true},
		{"plain", "package testpkg\nfunc F[N int](x [N]float32) [N]float32 { return x }", false},
	} {
		got, err := proxies.Build(fe, gxtest.BuildFunc(t, bld, tc.src, "F"), args)
		if tc.wantSlice && !errors.Is(err, proxies.ErrSliceParameter) {
			t.Errorf("Build(%s) error = %v, want ErrSliceParameter", tc.name, err)
		}
		if !tc.wantSlice && (err != nil || len(got) != 1 || got[0] == nil) {
			t.Errorf("Build(%s) = (%v, %v), want 1 non-nil proxy", tc.name, got, err)
		}
	}
}
