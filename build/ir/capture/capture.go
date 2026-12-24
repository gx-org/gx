// Package capture discovers variables captured by GX function literals.
package capture

import (
	"go/token"
	"slices"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
)

// Discover finds all caller *ir.LocalVarStorage variables captured by lit
// (including transitive references inside nested function literals) in
// deterministic first-reference order, and rejects unsupported captured storage
// kinds.
func Discover(lit *ir.FuncLit) ([]*ir.LocalVarStorage, error) {
	stors, err := discover(lit, false)
	if err != nil {
		return nil, err
	}
	var captured []*ir.LocalVarStorage
	for _, s := range stors {
		captured = append(captured, s.(*ir.LocalVarStorage))
	}
	return captured, nil
}

// DiscoverAll finds all caller local variables, parameters, receivers, and
// generic non-type parameters captured by lit (including transitive references
// inside nested function literals) in deterministic first-reference order.
func DiscoverAll(lit *ir.FuncLit) ([]ir.Storage, error) {
	return discover(lit, true)
}

func discover(lit *ir.FuncLit, allowAll bool) ([]ir.Storage, error) {
	if lit == nil {
		return nil, nil
	}
	finder := &captureFinder{
		definedLocals: make(map[*ir.LocalVarStorage]bool),
		definedVars:   make(map[*ir.VarExpr]bool),
		definedFields: make(map[*ir.Field]bool),
	}
	finder.registerFuncFields(lit.FType)
	if lit.Body != nil {
		lit.Body.Visit(finder)
	}

	var captured []ir.Storage
	seen := make(map[string]ir.Storage)
	for _, ref := range finder.refs {
		stor := unwrapStorage(ref)
		var candidate ir.Storage
		switch s := stor.(type) {
		case *ir.LocalVarStorage:
			if finder.definedLocals[s] || !ir.ValidIdent(s.NameDef()) {
				continue
			}
			candidate = s
		case *ir.FieldStorage:
			if s.Field != nil && finder.definedFields[s.Field.Origin()] {
				continue
			}
			if !allowAll {
				return nil, errors.Errorf("cannot capture caller parameter or field %q (%T) in function literal", storageName(s), s)
			}
			if s.Field == nil || !ir.ValidIdent(s.NameDef()) {
				continue
			}
			candidate = s
		case *ir.VarExpr:
			if finder.definedVars[s] || isPackageVar(s) {
				continue
			}
			if !allowAll {
				return nil, errors.Errorf("cannot capture caller variable %q (%T) in function literal", storageName(s), s)
			}
			if !ir.ValidIdent(s.NameDef()) {
				continue
			}
			candidate = s
		case *ir.GenericNonTypeParam:
			if !allowAll {
				return nil, errors.Errorf("cannot capture generic parameter %q (%T) in function literal", storageName(s), s)
			}
			if s.OrigField() == nil || !ir.ValidIdent(s.NameDef()) {
				continue
			}
			candidate = s
		default:
			continue
		}

		name := candidate.NameDef().Name
		if prev, exists := seen[name]; exists {
			if !sameStorage(prev, candidate) {
				if !allowAll {
					return nil, errors.Errorf("cannot capture multiple distinct local variables named %q in function literal", name)
				}
				return nil, errors.Errorf("cannot capture multiple distinct variables named %q in function literal", name)
			}
			continue
		}
		seen[name] = candidate
		captured = append(captured, candidate)
	}
	return captured, nil
}

func sameStorage(a, b ir.Storage) bool {
	if a == b {
		return true
	}
	if ga, ok := a.(*ir.GenericNonTypeParam); ok {
		gb, ok := b.(*ir.GenericNonTypeParam)
		return ok && ga.OrigField() != nil && gb.OrigField() != nil && ga.OrigField().Origin() == gb.OrigField().Origin()
	}
	return a.Same(b)
}

type captureFinder struct {
	definedLocals map[*ir.LocalVarStorage]bool
	definedVars   map[*ir.VarExpr]bool
	definedFields map[*ir.Field]bool
	refs          []ir.Storage
}

func (f *captureFinder) registerFuncFields(ft *ir.FuncType) {
	if ft == nil {
		return
	}
	for _, list := range []*ir.FieldList{ft.Receiver, ft.Params, ft.Results} {
		for _, field := range list.Fields() {
			f.definedFields[field.Origin()] = true
		}
	}
}

func (f *captureFinder) registerAssign(tok token.Token, stor ir.Storage) {
	if tok == token.DEFINE {
		if lv, ok := stor.(*ir.LocalVarStorage); ok {
			f.definedLocals[lv] = true
			return
		}
	}
	f.refs = append(f.refs, stor)
}

func (f *captureFinder) registerRange(r *ir.RangeStmt) {
	f.registerAssign(r.Src.Tok, r.Key)
	f.registerAssign(r.Src.Tok, r.Value)
}

func (f *captureFinder) Consider(node ir.IR, _, _ token.Pos) bool {
	switch n := node.(type) {
	case *ir.FuncLit:
		f.registerFuncFields(n.FType)
	case *ir.AssignExprStmt:
		tok := n.Src.Tok
		if tok != token.DEFINE && tok != token.ASSIGN {
			// Compound assignments (e.g. +=) create a fresh LocalVarStorage on the
			// LHS when lowered, while AssignExpr.visitWithAST skips BinaryExpr.X.
			// Visit BinaryExpr.X so op-assigns without a separate read still record
			// the target reference without registering the synthetic LHS storage.
			for _, a := range n.List {
				if bin, ok := a.X.(*ir.BinaryExpr); ok {
					bin.X.Visit(f)
				}
			}
			return true
		}
		for _, a := range n.List {
			f.registerAssign(tok, a.Storage)
		}
	case *ir.AssignCallStmt:
		for _, r := range n.List {
			f.registerAssign(n.Src.Tok, r.Storage)
		}
	case *ir.RangeStmt:
		f.registerRange(n)
	case *ir.UnrollStmt:
		f.registerRange(n.Range)
	case *ir.DeclStmt:
		for _, decl := range n.Decls {
			for _, vr := range decl.Exprs {
				f.definedVars[vr] = true
			}
		}
	case *ir.Ident:
		f.refs = append(f.refs, n.Stor)
	}
	return true
}

func unwrapStorage(stor ir.Storage) ir.Storage {
	for {
		switch s := stor.(type) {
		case *ir.AssignExpr:
			stor = s.Storage
		case *ir.AssignCallResult:
			stor = s.Storage
		default:
			return stor
		}
	}
}

func isPackageVar(s *ir.VarExpr) bool {
	if s.Decl == nil || s.Decl.FFile == nil || s.Decl.FFile.Package == nil || s.Decl.FFile.Package.Decls == nil {
		return false
	}
	return slices.Contains(s.Decl.FFile.Package.Decls.Vars, s.Decl)
}

func storageName(stor ir.Storage) string {
	if fs, ok := stor.(*ir.FieldStorage); ok && fs.Field == nil {
		return "<unnamed>"
	}
	if def := stor.NameDef(); def != nil && def.Name != "" {
		return def.Name
	}
	return "<unnamed>"
}
