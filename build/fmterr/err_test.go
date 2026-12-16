package fmterr_test

import (
	"fmt"
	"go/token"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestErrorsIsPreservesWrappedSentinel(t *testing.T) {
	errSentinel := errors.New("sentinel error")
	errSecond := errors.New("second sentinel")
	errUnrelated := errors.New("unrelated error")

	fset := token.NewFileSet()
	file := fset.AddFile("test.gx", 1, 10)
	node := &ast.Ident{NamePos: file.Pos(0), Name: "x"}
	pos := fmterr.At(fset, node)

	tests := []struct {
		name           string
		err            error
		wantMatch      []error
		wantNotMatch   []error
		wantSubstrings []string
	}{
		{
			name:         "fmterr_errorf_with_node",
			err:          fmterr.Errorf(fset, node, "outer context: %w", errSentinel),
			wantMatch:    []error{errSentinel},
			wantNotMatch: []error{errUnrelated},
			wantSubstrings: []string{
				"test.gx:1:1:",
				"outer context: sentinel error",
			},
		},
		{
			name:         "fmterr_errorf_nil_node",
			err:          fmterr.Errorf(fset, nil, "nil node context: %w", errSentinel),
			wantMatch:    []error{errSentinel},
			wantNotMatch: []error{errUnrelated},
			wantSubstrings: []string{
				"nil node context: sentinel error",
			},
		},
		{
			name:         "fmterr_errorf_multiple_wrapped",
			err:          fmterr.Errorf(fset, node, "first %w and second %w", errSentinel, errSecond),
			wantMatch:    []error{errSentinel, errSecond},
			wantNotMatch: []error{errUnrelated},
		},
		{
			name:         "pos_errorf",
			err:          pos.Errorf("at pos: %w", errSentinel),
			wantMatch:    []error{errSentinel},
			wantNotMatch: []error{errUnrelated},
			wantSubstrings: []string{
				"test.gx:1:1:",
				"at pos: sentinel error",
			},
		},
		{
			name:         "pos_prefix_with_direct",
			err:          fmterr.PosPrefixWith(fset, node, func() string { return "prefix: " })(errSentinel),
			wantMatch:    []error{errSentinel},
			wantNotMatch: []error{errUnrelated},
			wantSubstrings: []string{
				"test.gx:1:1:",
				"prefix: sentinel error",
			},
		},
		{
			name:         "pos_prefix_with_nested",
			err:          fmterr.PosPrefixWith(fset, node, func() string { return "prefix: " })(fmt.Errorf("inner: %w", errSentinel)),
			wantMatch:    []error{errSentinel},
			wantNotMatch: []error{errUnrelated},
			wantSubstrings: []string{
				"test.gx:1:1:",
				"prefix: inner: sentinel error",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.wantMatch {
				if !errors.Is(tc.err, want) {
					t.Errorf("errors.Is(%v, %v) = false, want true", tc.err, want)
				}
			}
			for _, unwanted := range tc.wantNotMatch {
				if errors.Is(tc.err, unwanted) {
					t.Errorf("errors.Is(%v, %v) = true, want false", tc.err, unwanted)
				}
			}
			msg := tc.err.Error()
			for _, substr := range tc.wantSubstrings {
				if !strings.Contains(msg, substr) {
					t.Errorf("err.Error() = %q, want substring %q", msg, substr)
				}
			}
			verbose := fmt.Sprintf("%+v", tc.err)
			if !strings.Contains(verbose, "Error generated at:") {
				t.Errorf("fmt.Sprintf(\"%%+v\", err) = %q, want stack trace header %q", verbose, "Error generated at:")
			}
		})
	}
}
