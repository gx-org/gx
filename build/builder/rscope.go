// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package builder

import (
	"go/token"
	"math/big"
	"reflect"
	"slices"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/api/options"
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/base/ordered"
	"github.com/gx-org/gx/build/builder/builtins"
	"github.com/gx-org/gx/build/builder/irb"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/base/scope"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/internal/interp/compeval/srcstore"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	irBuilder = *irb.Builder[*pkgResolveScope]

	cachedIR interface {
		ir() ir.IR
	}
)

func irBuild[N ir.IR](irs irBuilder, bNode irb.Node[*pkgResolveScope]) (N, bool) {
	n, ok := irs.Build(bNode)
	var nT N
	if n != nil {
		nT = n.(N)
	}
	return nT, ok
}

func irCache[N ir.IR](irs irBuilder, src ast.Node, bNode irb.Node[*pkgResolveScope]) (N, bool) {
	var n ir.IR
	if cached, isCached := bNode.(cachedIR); isCached {
		n = cached.ir()
	}
	ok := true
	if n == nil {
		n, ok = irs.Cache(bNode)
	}
	var nT N
	if !ok {
		return nT, irs.Scope().Err().AppendInternalf(src, "%T has not been built yet", bNode)
	}
	nT, ok = n.(N)
	if !ok {
		return nT, irs.Scope().Err().AppendInternalf(src, "cannot cast %T to %s", n, reflect.TypeFor[N]().Name())
	}
	return nT, ok
}

type (
	bodyBuilder func(compEval *compileEvaluator) bool

	pkgState struct {
		// dcls are dc
		dcls *decls
		// nspcpace is the package namespace.
		// Includes all the builtins as well as all package declarations.
		nspc scope.Scope[processNode]
		// ibld keeps track of all IR that have been built until now.
		ibld irBuilder
	}

	scheduler struct {
		funcs []func() bool
	}

	// pkgResolveScope is a package and its namespace with an error accumulator.
	// This context is used in the resolve phase.
	pkgResolveScope struct {
		*pkgProcScope

		funcRunner engine.Runners

		state *pkgState

		// unresolvedTypes maps named types declared in the package to their builder node
		// until their underlying type has been built. A nil value marks a type being resolved.
		unresolvedTypes map[*ir.NamedType]*namedType
		// resolveDepth tracks nested resolveNamedType calls; typeChecks run when it returns to 0.
		resolveDepth int
		typeChecks   []func() bool
		// methods is a mapping from type name to method name to method
		methods *ordered.Map[*ir.NamedType, *ordered.Map[string, *irFunc]]
		// fileScopes maps a builder file to its scope.
		fileScopes map[*file]*fileResolveScope

		// functions to run after function bodies have been built.
		bodyScheduler *scheduler
	}
)

func newPackageResolveScope(pscope *pkgProcScope) (*pkgResolveScope, bool) {
	s := &pkgResolveScope{
		pkgProcScope:  pscope,
		funcRunner:    surrogates.Runner(),
		methods:       ordered.NewMap[*ir.NamedType, *ordered.Map[string, *irFunc]](),
		state:         &pkgState{dcls: pscope.decls()},
		fileScopes:    make(map[*file]*fileResolveScope),
		bodyScheduler: &scheduler{},
	}
	pkg := pscope.bpkg.newPackageIR()
	s.state.ibld = irb.New(s, pkg)
	ok := true
	irBuiltins := make(map[string]processNode)
	builtinFile := newFile(s.bpkg, &ast.File{Name: pscope.bpkg.name})
	_, builtinFileOk := irBuild[*ir.File](s.state.ibld, builtinFile)
	ok = ok && builtinFileOk
	builtins.Register(func(tok token.Token, stor ir.Storage) {
		var bOk bool
		var pNode processNode
		if tok == token.FUNC {
			pNode, bOk = s.buildFuncProcessNode(builtinFile, stor)
		} else {
			pNode, bOk = s.buildStorageProcessNode(tok, stor)
		}
		ok = ok && bOk
		irBuiltins[stor.NameDef().Name] = pNode
	})
	builtinNS := scope.NewScopeWithValues(irBuiltins)
	s.state.nspc = scope.NewReadOnly[processNode](builtinNS, pscope.decls())

	for _, bFile := range pscope.bpkg.files {
		fscope, fileOk := s.prepareFileRScope(bFile)
		ok = ok && fileOk
		pkg.Files[fscope.File().Name()] = fscope.File()
		s.fileScopes[bFile] = fscope
	}
	return s, ok
}

func (s *pkgResolveScope) schedule(f func() bool) {
	s.bodyScheduler.funcs = append(s.bodyScheduler.funcs, f)
}

func (s *pkgResolveScope) runScheduled() bool {
	ok := true
	for len(s.bodyScheduler.funcs) > 0 {
		todo := slices.Clone(s.bodyScheduler.funcs)
		s.bodyScheduler.funcs = nil
		for _, f := range todo {
			ok = f() && ok
		}
	}
	return ok
}

func (s *pkgResolveScope) buildFuncProcessNode(bFile *file, store ir.Storage) (processNode, bool) {
	var pNode processNode
	var ok bool
	switch storeT := store.(type) {
	case *ir.FuncBuiltin:
		pNode = newProcessNode[function](token.FUNC, storeT.Src.Name, &importedFunc{
			bFile: bFile,
			fn:    storeT,
		})
		_, ok = irBuild[*ir.FuncBuiltin](s.state.ibld, pNode)
	case *ir.MacroKeyword:
		pNode = newProcessNode[*builtinMacroKeyword](token.FUNC, storeT.Src.Name, &builtinMacroKeyword{
			bFile: bFile,
			fn:    storeT,
		})
		_, ok = irBuild[*ir.MacroKeyword](s.state.ibld, pNode)
	default:
		return nil, s.Err().Append(fmterr.Internal(errors.Errorf("cannot register %s: %T not supported", store.NameDef().Name, storeT)))
	}
	return pNode, ok
}

func (s *pkgResolveScope) buildStorageProcessNode(tok token.Token, store ir.Storage) (processNode, bool) {
	pNode := newProcessNode(tok, store.NameDef(), store)
	s.state.ibld.Set(pNode, store)
	return pNode, true
}

func (s *pkgResolveScope) packageInterpreter() *interp.Base {
	hostEval := compeval.NewRegistry(s.bpkg.builder(), s.funcRunner)
	pkg := s.state.ibld.Pkg()
	pkg.Decls = s.state.ibld.Decls()
	var opts []options.PackageOption
	for _, decl := range pkg.Decls.Vars {
		for _, vr := range decl.Exprs {
			opt, err := compeval.NewOptionVariable(vr)
			if err != nil {
				s.Err().Append(err)
			}
			opts = append(opts, opt)
		}
	}
	itp, err := interp.New(hostEval, opts)
	if err != nil {
		s.Err().Append(err)
		return nil
	}
	return itp
}

func (s *pkgResolveScope) irBuilder() irBuilder {
	return s.state.ibld
}

func (s *pkgResolveScope) String() string {
	return gxfmt.String(s.state.nspc)
}

type (
	compEvalScope interface {
		fmterr.ErrAppender
		compEval() (*compileEvaluator, bool)
	}

	resolveScope interface {
		compEvalScope
		schedule(func() bool)
		nspace() *scope.RWScope[ir.Element]
		fileScope() *fileResolveScope
		toDefineScope() *defineLocalScope
		requireCompevalCall() bool
		canBeGeneric() bool
		deferNamedType() bool
		irBuilder() irBuilder
		// owner returns the declaration owning the IR built in the scope
		// (e.g. a function or a named type) or nil if no declaration owns it.
		owner() ir.SourceFile
		String() string
	}

	fileResolveScope struct {
		*pkgResolveScope

		bF   *file
		irF  *ir.File
		ev   *compileEvaluator
		nspc *scope.RWScope[processNode]
		deps map[string]*importedPackage
	}
)

var _ resolveScope = (*fileResolveScope)(nil)
var _ ir.SourceFile = (*fileResolveScope)(nil)

func (s *pkgResolveScope) prepareFileRScope(f *file) (*fileResolveScope, bool) {
	fScope := &fileResolveScope{
		pkgResolveScope: s,
		bF:              f,
		nspc:            scope.NewScope(s.state.nspc),
		deps:            make(map[string]*importedPackage),
	}
	ok := true
	for _, decl := range f.imports {
		dep, depOk := importPackage(s, decl)
		defineGlobal(fScope.nspc, token.IMPORT, decl.NameDef(), decl)
		fScope.deps[decl.Name()] = dep
		ok = ok && depOk
	}
	var fileOk bool
	fScope.irF, fileOk = irBuild[*ir.File](s.state.ibld, fScope.bFile())
	return fScope, ok && fileOk
}

func (s *pkgResolveScope) fileScope(f *file) (*fileResolveScope, bool) {
	fScope, ok := s.fileScopes[f]
	if !ok {
		fScope, ok = s.prepareFileRScope(f)
		s.fileScopes[f] = fScope
	}
	var evOk bool
	fScope.ev, evOk = fScope.newCompEval()
	return fScope, ok && evOk
}

func (s *fileResolveScope) procScope() procScope {
	return s.pkgProcScope.newFilePScope(s.bFile())
}

func (s *fileResolveScope) newCompEval() (*compileEvaluator, bool) {
	pkgitp := s.pkgResolveScope.packageInterpreter()
	return newEvaluator(pkgitp, s.File(), s.errs)
}

func (s *fileResolveScope) requireCompevalCall() bool {
	return false
}

func (s *fileResolveScope) canBeGeneric() bool {
	return false
}

func (s *fileResolveScope) deferNamedType() bool {
	return false
}

func (s *fileResolveScope) compEval() (*compileEvaluator, bool) {
	return s.ev, true
}

func (s *fileResolveScope) fileScope() *fileResolveScope {
	return s
}

func (s *fileResolveScope) bFile() *file {
	return s.bF
}

func (s *fileResolveScope) File() *ir.File {
	return s.irF
}

func (s *fileResolveScope) nspace() *scope.RWScope[ir.Element] {
	return s.ev.fitp.Context().Scope()
}

func (s *fileResolveScope) toDefineScope() *defineLocalScope {
	return nil
}

// owner returns nil: declarations set themselves as the owner of their IR with newOwnerScope.
func (s *fileResolveScope) owner() ir.SourceFile {
	return nil
}

// ownerResolveScope is a scope in which the IR is owned by a declaration.
type ownerResolveScope struct {
	resolveScope
	decl ir.SourceFile
}

var _ resolveScope = (*ownerResolveScope)(nil)

// newOwnerScope returns a scope in which the IR is owned by a declaration.
func newOwnerScope(rscope resolveScope, decl ir.SourceFile) *ownerResolveScope {
	return &ownerResolveScope{resolveScope: rscope, decl: decl}
}

func (s *ownerResolveScope) owner() ir.SourceFile {
	return s.decl
}

type (
	stmtResolveScope interface {
		localScope
		funcType() *ir.FuncType
	}

	fnResolveScope interface {
		resolveScope
		funcType() *ir.FuncType
	}

	funcResolveScope struct {
		resolveScope
		fType *ir.FuncType

		bodyCE *compileEvaluator
	}
)

func compEvalForFuncType(rscope compEvalScope, src ast.Node, ftype *ir.FuncType) (*compileEvaluator, []ir.Element, bool) {
	compEval, compEvalOk := rscope.compEval()
	if !compEvalOk {
		return nil, nil, false
	}
	// Define all type parameters as generic.
	sigMap, ok := evalGenericValues(compEval, ftype)
	if !ok {
		return nil, nil, false
	}
	// Define all arguments.
	var fields []*ir.Field
	fields = append(fields, ftype.Receiver.Fields()...)
	fields = append(fields, ftype.Params.Fields()...)
	args := make([]ir.Element, len(fields))
	fields = append(fields, ftype.Results.Fields()...) // Results not included in the arguments.
	for i, field := range fields {
		if field.Name == nil {
			continue
		}
		srVal, err := surrogates.FieldRoot(field, field.Storage())
		if err != nil {
			return nil, nil, rscope.Err().AppendAt(src, err)
		}
		lkVal, err := srcstore.Link(field.Storage(), srVal)
		if err != nil {
			return nil, nil, rscope.Err().AppendAt(src, err)
		}
		if i < len(args) {
			args[i] = lkVal
		}
		context.Define(sigMap, field.Name, lkVal)
	}
	sub, ok := compEval.sub(nil, sigMap)
	return sub, args, ok
}

func newFuncScope(rscope resolveScope, fType *ir.FuncType) (*funcResolveScope, bool) {
	fnScope := &funcResolveScope{
		resolveScope: rscope,
		fType:        fType,
	}
	if fType == nil {
		return fnScope, true
	}
	var ok bool
	fnScope.bodyCE, _, ok = compEvalForFuncType(rscope, fType.BaseType.Node(), fType)
	return fnScope, ok
}

func (s *funcResolveScope) funcType() *ir.FuncType {
	return s.fType
}

func (s *funcResolveScope) nspace() *scope.RWScope[ir.Element] {
	return s.bodyCE.fitp.Context().Scope()
}

func (s *funcResolveScope) setFuncValue(fn ir.PkgFunc) bool {
	var ok bool
	s.bodyCE, ok = s.bodyCE.sub(nil, map[string]ir.Element{
		fn.Name(): elements.NewFunc(fn, nil),
	})
	return ok
}

func (s *funcResolveScope) compEval() (*compileEvaluator, bool) {
	return s.bodyCE, true
}

type (
	localScope interface {
		resolveScope
		update(s ir.Storage, el ir.Element) bool
		evalAxisExpr(ir.Expr) (ir.Expr, bool)
	}

	blockResolveScope struct {
		fnResolveScope
		compeval *compileEvaluator
	}
)

var _ localScope = (*blockResolveScope)(nil)

func newBlockScope(rscope fnResolveScope, block stmtNode) (*blockResolveScope, bool) {
	s := &blockResolveScope{fnResolveScope: rscope}
	parentCompEval, cpok := s.fnResolveScope.compEval()
	var subok bool
	s.compeval, subok = parentCompEval.sub(nil, nil)
	return s, cpok && subok
}

func (s *blockResolveScope) nspace() *scope.RWScope[ir.Element] {
	return s.compeval.fitp.Context().Scope()
}

func (s *blockResolveScope) update(store ir.Storage, el ir.Element) bool {
	var ok bool
	s.compeval, ok = s.compeval.update(store, el)
	return ok
}

func (s *blockResolveScope) updateAll(sub map[ir.Storage]ir.Element) bool {
	if sub == nil {
		return true
	}
	ok := true
	for k, v := range sub {
		ok = s.update(k, v) && ok
	}
	return ok
}

func evalAxisExpr(rscope resolveScope, x ir.Expr) (ir.Expr, bool) {
	compeval, ok := rscope.compEval()
	if !ok {
		return x, false
	}
	evalX, err := ir.CompEvalExprSingle(compeval, x)
	if err != nil {
		return x, rscope.Err().AppendAt(x.Node(), err)
	}
	return evalX, true
}

func (s *blockResolveScope) evalAxisExpr(x ir.Expr) (ir.Expr, bool) {
	return evalAxisExpr(s, x)
}

func (s *blockResolveScope) compEval() (*compileEvaluator, bool) {
	return s.compeval, true
}

func (s *blockResolveScope) String() string {
	return s.compeval.String()
}

type ephemeralResolveScope struct {
	resolveScope
	ce *compileEvaluator
}

var _ localScope = (*ephemeralResolveScope)(nil)

func newEphemeralResolveScope(parent resolveScope, src ast.Node) (*ephemeralResolveScope, bool) {
	ce, cpok := parent.compEval()
	var sbok bool
	ce, sbok = ce.sub(nil, nil)
	return &ephemeralResolveScope{resolveScope: parent, ce: ce}, cpok && sbok
}

func (s *ephemeralResolveScope) update(store ir.Storage, el ir.Element) bool {
	s.ce.fitp.Context().Scope().Define(store.NameDef().Name, el)
	return true
}

func (s *ephemeralResolveScope) nspace() *scope.RWScope[ir.Element] {
	return s.ce.fitp.Context().Scope()
}

func (s *ephemeralResolveScope) compEval() (*compileEvaluator, bool) {
	return s.ce, true
}

func (s *ephemeralResolveScope) evalAxisExpr(x ir.Expr) (ir.Expr, bool) {
	return x, true
}

func (s *ephemeralResolveScope) String() string {
	return "ephemeralResolveScope: \n" + s.ce.String()
}

type requireCompEval struct {
	resolveScope
}

func newRequireCompEvalScope(parent resolveScope) *requireCompEval {
	return &requireCompEval{resolveScope: parent}
}

func (s *requireCompEval) requireCompevalCall() bool {
	return true
}

type genericTypeScope struct {
	resolveScope
}

func newGenericTypeScope(parent resolveScope) *genericTypeScope {
	return &genericTypeScope{resolveScope: parent}
}

func (s *genericTypeScope) canBeGeneric() bool {
	return true
}

type deferNamedTypeScope struct {
	localScope
	deferNamed bool
}

func (s *deferNamedTypeScope) deferNamedType() bool {
	return s.deferNamed
}

func withDeferNamedType(lscope localScope, deferNamed bool) localScope {
	if lscope.deferNamedType() == deferNamed {
		return lscope
	}
	return &deferNamedTypeScope{localScope: lscope, deferNamed: deferNamed}
}

type arrayLitResolveScope struct {
	resolveScope
}

var _ localScope = (*arrayLitResolveScope)(nil)

func newArrayLitResolveScope(parent resolveScope) *arrayLitResolveScope {
	return &arrayLitResolveScope{resolveScope: parent}
}

func (s *arrayLitResolveScope) update(store ir.Storage, el ir.Element) bool {
	return s.Err().Appendf(store.Node(), "cannot define %s in an array literal expression", store.NameDef().Name)
}

func (s *arrayLitResolveScope) evalAxisExpr(x ir.Expr) (ir.Expr, bool) {
	return x, true
}

type (
	compositeLitResolveScope interface {
		resolveScope
		dtype() ir.Type
		sub(ast.Node) (compositeLitResolveScope, bool)
		want() ir.Type
		newInferCompositeType(src *ast.CompositeLit, exprs []ir.Expr) (ir.Expr, bool)
	}

	arrayResolveScope struct {
		resolveScope
		parent      *arrayResolveScope
		currentRank int
		current     ir.ArrayType
	}
)

var _ compositeLitResolveScope = (*arrayResolveScope)(nil)

func toArrayLitScope(rscope resolveScope, want ir.ArrayType) *arrayResolveScope {
	return &arrayResolveScope{
		resolveScope: rscope,
		current:      want,
	}
}

func (s *arrayResolveScope) dtype() ir.Type {
	return s.current.DataType()
}

func (s *arrayResolveScope) want() ir.Type {
	infer := toInferRank(s.current.Rank())
	if infer != nil {
		return nil
	}
	return s.current
}

func (s *arrayResolveScope) appendAxisToInferredRanks(ax ir.AxisLengths) {
	infer := toInferRank(s.current.Rank())
	if infer == nil {
		return
	}
	underlying := underlyingRank(infer)
	underlying.Ax = append(underlying.Ax, ax)
	if s.parent == nil {
		return
	}
	s.parent.appendAxisToInferredRanks(ax)
}

func (s *arrayResolveScope) sub(src ast.Node) (compositeLitResolveScope, bool) {
	elt, ok := s.current.ElementType()
	if !ok {
		return s, s.Err().Appendf(src, "unexpected literal for type %s ", s.current.ReferString(s.fileScope().File()))
	}
	eltArray := ir.ToArrayType(elt)
	if eltArray == nil {
		return s, s.Err().AppendInternalf(src, "invalid element type %s ", elt.ReferString(s.fileScope().File()))
	}
	currentRank := s.currentRank + 1
	if infer := toInferRank(s.current.Rank()); infer != nil {
		if infer.Rank() == nil {
			infer.SetRank(&ir.Rank{
				Ax: []ir.AxisLengths{&ir.AxisInfer{}},
			})
		}
	}
	return &arrayResolveScope{
		resolveScope: s.resolveScope,
		parent:       s,
		current:      eltArray,
		currentRank:  currentRank,
	}, true
}

func underlyingRank(r ir.ArrayRank) *ir.Rank {
	switch rT := r.(type) {
	case *ir.Rank:
		return rT
	case *ir.RankInfer:
		if rT.Rank() == nil {
			rT.SetRank(&ir.Rank{})
		}
		return underlyingRank(rT.Rank())
	}
	return nil
}

func toInferRank(r ir.ArrayRank) *ir.RankInfer {
	infer, ok := r.(*ir.RankInfer)
	if !ok {
		return nil
	}
	return infer
}

func (s *arrayResolveScope) rootRank() ir.ArrayRank {
	cur := s
	for cur.parent != nil {
		cur = cur.parent
	}
	return cur.current.Rank()
}

func (s *arrayResolveScope) newInferCompositeType(src *ast.CompositeLit, exprs []ir.Expr) (ir.Expr, bool) {
	numExprs := len(exprs)
	// Implicit literal: we require an explicit rank.
	parentInfer := toInferRank(s.rootRank())
	ext := &ir.ArrayLitExpr{Src: src, Typ: s.current, Elts: exprs}
	if numExprs == 0 {
		if parentInfer == nil {
			return ext, true
		}
		return ext, s.Err().Appendf(src, "cannot infer rank: empty literal")
	}
	// We can now check compare the number of elements to the axis length.
	got := &ir.AxisExpr{X: &ir.NumberCastExpr{
		X: &ir.NumberInt{
			Src: &ast.BasicLit{ValuePos: src.Pos()},
			Val: big.NewInt(int64(numExprs)),
		},
		Typ: ir.IntType(),
	}}
	axis := s.current.Rank().Axes()[0]
	toInfer, _ := axis.(*ir.AxisInfer)
	if toInfer != nil && toInfer.X == nil {
		toInfer.X = got
		if s.parent != nil {
			s.parent.appendAxisToInferredRanks(toInfer)
		}
	}
	if !axisEqual(s, src, axis, got) {
		return ext, s.Err().Appendf(src, "cannot assign %d element(s) to axis length %s", numExprs, axis.SourceString(s.fileScope().File()))
	}
	return ext, true
}

type sliceResolveScope struct {
	resolveScope
	dt  *ir.TypeValExpr
	typ ir.Type
}

var _ compositeLitResolveScope = (*sliceResolveScope)(nil)

func newSliceLitScope(rscope resolveScope, want *ir.SliceType) *sliceResolveScope {
	return &sliceResolveScope{
		resolveScope: rscope,
		dt:           want.DType,
		typ:          want,
	}
}

func (s *sliceResolveScope) dtype() ir.Type {
	return s.dt.Val()
}

func (s *sliceResolveScope) sub(src ast.Node) (compositeLitResolveScope, bool) {
	slicer, ok := s.typ.(ir.SlicerType)
	if !ok {
		return s, s.Err().AppendInternalf(src, "invalid composite literal element type %s ", s.typ.ReferString(s.fileScope().File()))
	}
	elt, ok := slicer.ElementType()
	if !ok {
		return s, s.Err().AppendInternalf(src, "unexpected literal for type %s ", slicer.ReferString(s.fileScope().File()))
	}
	if elt.Kind() == irkind.Array {
		return toArrayLitScope(s.resolveScope, ir.ToArrayType(elt)), true
	}
	return &sliceResolveScope{
		resolveScope: s,
		dt:           s.dt,
		typ:          elt,
	}, true
}

func (s *sliceResolveScope) want() ir.Type {
	return s.typ
}

func (s *sliceResolveScope) newInferCompositeType(src *ast.CompositeLit, exprs []ir.Expr) (ir.Expr, bool) {
	return &ir.SliceLitExpr{
		Src:  src,
		Elts: exprs,
		Typ:  s.want(),
	}, true
}

type (
	defineLocalF     func(s localScope, storage *ir.FieldStorage) bool
	defineLocalScope struct {
		localScope
		ftype *ir.FuncType
		def   defineLocalF
	}
)

func toDefineScope(scope localScope) (*defineLocalScope, bool) {
	dScope, ok := scope.(*defineLocalScope)
	if ok {
		return dScope, true
	}
	return newDefineScope(scope, nil), true
}

func newDefineScope(scope localScope, def defineLocalF) *defineLocalScope {
	if scope == nil {
		panic("nil scope")
	}
	return &defineLocalScope{localScope: scope, def: def}
}

func (s *defineLocalScope) define(storage *ir.FieldStorage) {
	if s.def == nil {
		return
	}
	s.def(s, storage)
}
