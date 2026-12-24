package capture_test

import (
	"embed"
	"go/token"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir/capture"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/src/gx/ast"
)

//go:embed testdata/*.gx
var testdataFS embed.FS

type funcLitCollector struct {
	lits []*ir.FuncLit
}

func (c *funcLitCollector) Consider(node ir.IR, _, _ token.Pos) bool {
	if lit, ok := node.(*ir.FuncLit); ok {
		c.lits = append(c.lits, lit)
	}
	return true
}

func findFuncDecl(pkg *ir.Package, fnName string) *ir.FuncDecl {
	if fn := pkg.FindFunc(fnName); fn != nil {
		fnDecl, _ := fn.(*ir.FuncDecl)
		return fnDecl
	}
	for _, tp := range pkg.Decls.Types {
		for _, m := range tp.Methods() {
			if m.Name() == fnName {
				fnDecl, _ := m.(*ir.FuncDecl)
				return fnDecl
			}
		}
	}
	return nil
}

func buildTestPackage(t *testing.T, pkgName, filename string) *ir.Package {
	t.Helper()
	bld := builder.New()
	pkg, err := bld.BuildFiles("", pkgName, testdataFS, []string{filename})
	if err != nil {
		t.Fatalf("BuildFiles(%q) failed: %v", filename, err)
	}
	return pkg.IR()
}

func findTestFuncLits(t *testing.T, pkg *ir.Package, fnName string) []*ir.FuncLit {
	t.Helper()
	fnDecl := findFuncDecl(pkg, fnName)
	if fnDecl == nil {
		t.Fatalf("function %q not found", fnName)
	}
	var collector funcLitCollector
	fnDecl.Body.Visit(&collector)
	if len(collector.lits) == 0 {
		t.Fatalf("no *ir.FuncLit found in %q", fnName)
	}
	return collector.lits
}

func captureNames[S ir.Storage](lvs []S) []string {
	if len(lvs) == 0 {
		return nil
	}
	names := make([]string, len(lvs))
	for i, lv := range lvs {
		names[i] = lv.NameDef().Name
	}
	return names
}

func TestDiscoverLocalVarStorage(t *testing.T) {
	pkg := buildTestPackage(t, "captures", "testdata/captures.gx")
	tests := []struct {
		fnName    string
		litIndex  int
		wantNames []string
	}{
		{
			fnName: "NoCapturesParamsAndOwnLocals",
		},
		{
			fnName: "OwnRangeAndUnrollLoopVarsNotCaptured",
		},
		{
			fnName:    "SingleAssignLocalCapture",
			wantNames: []string{"k"},
		},
		{
			fnName:    "ReassignedLocalAndMultiAssignCallResult",
			wantNames: []string{"k", "u", "v", "w"},
		},
		{
			fnName:    "WriteOnlyAssignAndCallReassignments",
			wantNames: []string{"k", "m", "n"},
		},
		{
			fnName:    "WriteOnlyRangeLoopVarReassignment",
			wantNames: []string{"v"},
		},
		{
			fnName:    "RangeLoopKeyAndValueCaptures",
			wantNames: []string{"i", "v"},
		},
		{
			fnName:    "UnrollLoopKeyAndValueCaptures",
			wantNames: []string{"i", "v"},
		},
		{
			fnName:    "NestedFuncLitCapturesOuterCallerLocal",
			wantNames: []string{"outer"},
		},
		{
			fnName:    "NestedFuncLitInnerCapturesBothCallerAndEnclosingLocal",
			litIndex:  1,
			wantNames: []string{"mid", "outer"},
		},
		{
			fnName: "NestedFuncLitUsesOuterParamNotCapturedByOuter",
		},
		{
			fnName:    "IfInitLocalAndOpassignInChildBlock",
			wantNames: []string{"base"},
		},
		{
			fnName:    "IfInitSiblingShadowing",
			wantNames: []string{"base"},
		},
		{
			fnName:    "IfInitCapturedByFuncLit",
			wantNames: []string{"shadow"},
		},
		{
			fnName:    "OpassignPreservesFirstReferenceOrder",
			wantNames: []string{"m", "k"},
		},
		{
			fnName:    "PackageConstAndStaticVarAreNotCaptured",
			wantNames: []string{"k"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.fnName, func(t *testing.T) {
			lits := findTestFuncLits(t, pkg, tc.fnName)
			if tc.litIndex >= len(lits) {
				t.Fatalf("litIndex %d out of range (%d literals)", tc.litIndex, len(lits))
			}
			got, err := capture.Discover(lits[tc.litIndex])
			if err != nil {
				t.Fatalf("capture.Discover(%s) unexpected error: %v", tc.fnName, err)
			}
			gotNames := captureNames(got)
			if diff := cmp.Diff(tc.wantNames, gotNames); diff != "" {
				t.Errorf("capture.Discover(%s) diff (-want +got):\n%s", tc.fnName, diff)
			}
		})
	}
}

func TestDiscoverNilFieldsAndStorage(t *testing.T) {
	kVar := irhelper.LocalVar("k", ir.Float32Type())
	kIdent := irhelper.Ident(kVar)
	kIdent.Src.NamePos = 1

	recvFields := irhelper.Fields("r", ir.Float32Type())
	origParam := irhelper.Field("p", ir.Float32Type(), nil)
	clonedParams := irhelper.CloneFields(irhelper.Fields(origParam))
	recvIdent := &ir.Ident{Src: &ast.Ident{NamePos: 1}, Stor: recvFields.Fields()[0].Storage()}
	origParamIdent := &ir.Ident{Src: &ast.Ident{NamePos: 1}, Stor: origParam.Storage()}

	tests := []struct {
		name      string
		lit       *ir.FuncLit
		wantNames []string
	}{
		{
			name: "nil_funclit",
			lit:  nil,
		},
		{
			name: "nil_body",
			lit: &ir.FuncLit{
				FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields()),
			},
		},
		{
			name: "nil_functype_with_capture",
			lit: &ir.FuncLit{
				Body: &ir.BlockStmt{
					Src: &ast.BlockStmt{Lbrace: 1, Rbrace: 2},
					List: []ir.Stmt{
						&ir.ReturnStmt{
							Src:     &ast.ReturnStmt{Return: 1},
							Results: []ir.Expr{kIdent},
						},
					},
				},
			},
			wantNames: []string{"k"},
		},
		{
			name: "nil_body_and_functype",
			lit:  &ir.FuncLit{},
		},
		{
			name: "ident_with_nil_storage",
			lit: &ir.FuncLit{
				FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields()),
				Body: &ir.BlockStmt{
					Src: &ast.BlockStmt{Lbrace: 1, Rbrace: 2},
					List: []ir.Stmt{
						&ir.ReturnStmt{
							Src:     &ast.ReturnStmt{Return: 1},
							Results: []ir.Expr{&ir.Ident{Src: &ast.Ident{NamePos: 1, Name: "x"}}},
						},
					},
				},
			},
		},
		{
			name: "receiver_and_cloned_origin_fields",
			lit: &ir.FuncLit{
				FType: irhelper.FuncType(nil, recvFields, clonedParams, irhelper.Fields()),
				Body: &ir.BlockStmt{
					Src: &ast.BlockStmt{Lbrace: 1, Rbrace: 2},
					List: []ir.Stmt{
						&ir.ReturnStmt{
							Src:     &ast.ReturnStmt{Return: 1},
							Results: []ir.Expr{recvIdent, origParamIdent},
						},
					},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := capture.Discover(tc.lit)
			if err != nil {
				t.Fatalf("capture.Discover(%s) unexpected error: %v", tc.name, err)
			}
			gotNames := captureNames(got)
			if diff := cmp.Diff(tc.wantNames, gotNames); diff != "" {
				t.Errorf("capture.Discover(%s) diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestDiscoverRejectsUnsupportedStorage(t *testing.T) {
	pkg := buildTestPackage(t, "unsupported", "testdata/unsupported.gx")
	tests := []struct {
		fnName   string
		litIndex int
		wantErr  string
	}{
		{
			fnName:  "CallerParamFieldStorage",
			wantErr: "parameter or field",
		},
		{
			fnName:  "CallerParamOpassign",
			wantErr: "parameter or field",
		},
		{
			fnName:  "CallerReceiverFieldStorage",
			wantErr: "parameter or field",
		},
		{
			fnName:   "NestedFuncLitCapturesEnclosingFuncLitParam",
			litIndex: 1,
			wantErr:  "parameter or field",
		},
		{
			fnName:  "CallerVarDeclStorage",
			wantErr: "caller variable",
		},
		{
			fnName:  "CallerGenericParamValueRef",
			wantErr: "parameter or field",
		},
	}

	for _, tc := range tests {
		t.Run(tc.fnName, func(t *testing.T) {
			lits := findTestFuncLits(t, pkg, tc.fnName)
			if tc.litIndex >= len(lits) {
				t.Fatalf("litIndex %d out of range (%d literals)", tc.litIndex, len(lits))
			}
			got, err := capture.Discover(lits[tc.litIndex])
			if err == nil {
				t.Fatalf("capture.Discover(%s) = %v, want error containing %q", tc.fnName, captureNames(got), tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("capture.Discover(%s) error = %q, want substring %q", tc.fnName, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestDiscoverAll(t *testing.T) {
	unsupportedPkg := buildTestPackage(t, "unsupported", "testdata/unsupported.gx")
	capturesPkg := buildTestPackage(t, "captures", "testdata/captures.gx")

	tests := []struct {
		name      string
		pkg       *ir.Package
		fnName    string
		litIndex  int
		wantNames []string
	}{
		{
			name:      "caller_param",
			pkg:       unsupportedPkg,
			fnName:    "CallerParamFieldStorage",
			wantNames: []string{"p"},
		},
		{
			name:      "caller_param_opassign",
			pkg:       unsupportedPkg,
			fnName:    "CallerParamOpassign",
			wantNames: []string{"p"},
		},
		{
			name:      "caller_receiver",
			pkg:       unsupportedPkg,
			fnName:    "CallerReceiverFieldStorage",
			wantNames: []string{"r"},
		},
		{
			name:      "enclosing_funclit_param",
			pkg:       unsupportedPkg,
			fnName:    "NestedFuncLitCapturesEnclosingFuncLitParam",
			litIndex:  1,
			wantNames: []string{"a"},
		},
		{
			name:      "caller_var_decl",
			pkg:       unsupportedPkg,
			fnName:    "CallerVarDeclStorage",
			wantNames: []string{"v"},
		},
		{
			name:      "caller_generic_param",
			pkg:       unsupportedPkg,
			fnName:    "CallerGenericParamValueRef",
			wantNames: []string{"M"},
		},
		{
			name:      "local_vars_still_discovered",
			pkg:       capturesPkg,
			fnName:    "ReassignedLocalAndMultiAssignCallResult",
			wantNames: []string{"k", "u", "v", "w"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lits := findTestFuncLits(t, tc.pkg, tc.fnName)
			if tc.litIndex >= len(lits) {
				t.Fatalf("litIndex %d out of range (%d literals)", tc.litIndex, len(lits))
			}
			got, err := capture.DiscoverAll(lits[tc.litIndex])
			if err != nil {
				t.Fatalf("capture.DiscoverAll(%s) unexpected error: %v", tc.name, err)
			}
			gotNames := captureNames(got)
			if diff := cmp.Diff(tc.wantNames, gotNames); diff != "" {
				t.Errorf("capture.DiscoverAll(%s) diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestDiscoverAllSyntheticIR(t *testing.T) {
	wrapReturn := func(exprs ...ir.Expr) *ir.FuncLit {
		return &ir.FuncLit{
			FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields()),
			Body: &ir.BlockStmt{
				Src: &ast.BlockStmt{Lbrace: 1, Rbrace: 2},
				List: []ir.Stmt{
					&ir.ReturnStmt{
						Src:     &ast.ReturnStmt{Return: 1},
						Results: exprs,
					},
				},
			},
		}
	}
	identFor := func(stor ir.Storage) *ir.Ident {
		return &ir.Ident{
			Src:  &ast.Ident{NamePos: 1},
			Stor: stor,
		}
	}

	mField := &ir.Field{
		Name:  &ast.Ident{Name: "M"},
		Group: &ir.FieldGroup{Type: ir.TypeExpr(nil, ir.IntType())},
	}
	m1 := ir.NewGenericNonTypeParam(mField)
	m2 := ir.NewGenericNonTypeParam(&ir.Field{
		Name:  &ast.Ident{Name: "M"},
		Group: &ir.FieldGroup{Type: ir.TypeExpr(nil, ir.IntType())},
		Orig:  mField,
	})
	mGot, err := capture.DiscoverAll(wrapReturn(identFor(m1), identFor(m2)))
	if err != nil {
		t.Fatalf("DiscoverAll(dedup generic non-type param) unexpected error: %v", err)
	}
	if diff := cmp.Diff([]string{"M"}, captureNames(mGot)); diff != "" {
		t.Errorf("DiscoverAll(dedup generic non-type param) diff (-want +got):\n%s", diff)
	}

	p1 := irhelper.Field("dup", ir.Float32Type(), nil)
	p2 := irhelper.Field("dup", ir.Float32Type(), nil)
	if got, err := capture.DiscoverAll(wrapReturn(identFor(p1.Storage()), identFor(p2.Storage()))); err == nil || !strings.Contains(err.Error(), `cannot capture multiple distinct variables named "dup"`) {
		t.Errorf("DiscoverAll(colliding fields) = (%v, %v), want distinct-variables error", captureNames(got), err)
	}

	unnamedGot, err := capture.DiscoverAll(wrapReturn(
		identFor(&ir.FieldStorage{}),
		identFor(&ir.VarExpr{}),
		identFor(ir.NewGenericNonTypeParam(&ir.Field{})),
	))
	if err != nil {
		t.Fatalf("DiscoverAll(unnamed synthetic storages) unexpected error: %v", err)
	}
	if len(unnamedGot) != 0 {
		t.Errorf("DiscoverAll(unnamed synthetic storages) = %v, want empty", captureNames(unnamedGot))
	}
}

func TestDiscoverRejectsSyntheticIR(t *testing.T) {
	wrapReturn := func(exprs ...ir.Expr) *ir.FuncLit {
		return &ir.FuncLit{
			FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields()),
			Body: &ir.BlockStmt{
				Src: &ast.BlockStmt{Lbrace: 1, Rbrace: 2},
				List: []ir.Stmt{
					&ir.ReturnStmt{
						Src:     &ast.ReturnStmt{Return: 1},
						Results: exprs,
					},
				},
			},
		}
	}
	identFor := func(stor ir.Storage) *ir.Ident {
		return &ir.Ident{
			Src:  &ast.Ident{NamePos: 1},
			Stor: stor,
		}
	}

	k1 := irhelper.LocalVar("k", ir.Float32Type())
	k2 := irhelper.LocalVar("k", ir.Float32Type())

	tests := []struct {
		name    string
		lit     *ir.FuncLit
		wantErr string
	}{
		{
			name:    "generic_non_type_param",
			lit:     wrapReturn(identFor(irhelper.AxisLenName("M"))),
			wantErr: "generic parameter",
		},
		{
			name:    "colliding_local_var_names",
			lit:     wrapReturn(identFor(k1), identFor(k2)),
			wantErr: `cannot capture multiple distinct local variables named "k"`,
		},
		{
			name:    "unnamed_field_storage_nil_field",
			lit:     wrapReturn(identFor(&ir.FieldStorage{})),
			wantErr: "<unnamed>",
		},
		{
			name:    "unnamed_field_storage_nil_namedef",
			lit:     wrapReturn(identFor(&ir.FieldStorage{Field: &ir.Field{}})),
			wantErr: "<unnamed>",
		},
		{
			name:    "unnamed_var_expr_nil_namedef",
			lit:     wrapReturn(identFor(&ir.VarExpr{})),
			wantErr: "<unnamed>",
		},
		{
			name:    "unnamed_var_expr_empty_namedef",
			lit:     wrapReturn(identFor(&ir.VarExpr{VName: &ast.Ident{}})),
			wantErr: "<unnamed>",
		},
		{
			name:    "unnamed_generic_non_type_param",
			lit:     wrapReturn(identFor(ir.NewGenericNonTypeParam(&ir.Field{}))),
			wantErr: "<unnamed>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := capture.Discover(tc.lit)
			if err == nil {
				t.Fatalf("capture.Discover(%s) = %v, want error containing %q", tc.name, captureNames(got), tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("capture.Discover(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}
