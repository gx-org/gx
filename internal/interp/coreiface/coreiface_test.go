package coreiface_test

import (
	"testing"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
)

type fakeEvaluator struct{}

func (fakeEvaluator) File() *ir.File                       { return nil }
func (fakeEvaluator) EvalExpr(ir.Expr) (ir.Element, error) { return nil, undef.Err() }
func (e fakeEvaluator) Sub(*ir.File, map[string]ir.Element) (ir.Evaluator, error) {
	return e, nil
}

type fakeFixedSlice struct {
	elts    []ir.Element
	rank    int
	lenErr  error
	gotEval ir.Evaluator
}

func (s *fakeFixedSlice) Type() ir.Type { return ir.IntSliceType() }
func (s *fakeFixedSlice) Length(ev ir.Evaluator) (int, error) {
	s.gotEval = ev
	return s.rank, s.lenErr
}
func (s *fakeFixedSlice) Len() int               { return len(s.elts) }
func (s *fakeFixedSlice) Elements() []ir.Element { return s.elts }

type underWrapper struct{ ir.Element }

func (u underWrapper) Under() (ir.Element, error) { return u.Element, nil }

type bareWrapper struct{ inner ir.Element }

func (b bareWrapper) Type() ir.Type         { return b.inner.Type() }
func (b bareWrapper) Store() ir.Storage     { return nil }
func (b bareWrapper) BareValue() ir.Element { return b.inner }

type withElementsStub struct {
	typ  ir.Type
	elts []ir.Element
}

func (w withElementsStub) Type() ir.Type          { return w.typ }
func (w withElementsStub) Elements() []ir.Element { return w.elts }

type elemStub struct{ typ ir.Type }

func (e elemStub) Type() ir.Type { return e.typ }

func TestConcreteSlice(t *testing.T) {
	known := elemStub{typ: ir.IntType()}
	unknown := elemStub{typ: ir.UnknownType()}
	nestedUnknown := withElementsStub{typ: ir.IntType(), elts: []ir.Element{unknown}}
	lengthErr := errors.New("length failed")
	ev := fakeEvaluator{}

	t.Run("concrete", func(t *testing.T) {
		sl := &fakeFixedSlice{elts: []ir.Element{known, known}, rank: 2}
		got, err := coreiface.ConcreteSlice(ev, sl)
		if err != nil || got != sl || sl.gotEval != ev {
			t.Fatalf("ConcreteSlice() = (%v, %v, eval=%v), want (%v, nil, %v)", got, err, sl.gotEval, sl, ev)
		}
	})

	t.Run("unwraps_bare_and_under", func(t *testing.T) {
		sl := &fakeFixedSlice{elts: []ir.Element{known}, rank: 1}
		if got, err := coreiface.ConcreteSlice(nil, bareWrapper{underWrapper{sl}}); err != nil || got != sl {
			t.Fatalf("ConcreteSlice() = (%v, %v), want (%v, nil)", got, err, sl)
		}
	})

	cases := []struct {
		name      string
		el        ir.Element
		wantUndef bool
		wantErr   error
	}{
		{name: "nil", el: nil, wantUndef: true},
		{name: "non_slice", el: known, wantUndef: true},
		{name: "length_undef", el: &fakeFixedSlice{elts: []ir.Element{known}, lenErr: undef.Err()}, wantUndef: true},
		{name: "length_error", el: &fakeFixedSlice{elts: []ir.Element{known}, lenErr: lengthErr}, wantErr: lengthErr},
		{name: "rank_mismatch", el: &fakeFixedSlice{elts: []ir.Element{known}, rank: 2}, wantUndef: true},
		{name: "unknown_element", el: &fakeFixedSlice{elts: []ir.Element{unknown}, rank: 1}, wantUndef: true},
		{name: "nested_unknown", el: &fakeFixedSlice{elts: []ir.Element{nestedUnknown}, rank: 1}, wantUndef: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := coreiface.ConcreteSlice(ev, tc.el)
			if tc.wantUndef {
				if !undef.Is(err) {
					t.Fatalf("ConcreteSlice() = (%v, %v), want undef", got, err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ConcreteSlice() = (%v, %v), want error %v", got, err, tc.wantErr)
			}
		})
	}
}
