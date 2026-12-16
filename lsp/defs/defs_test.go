package defs_test

import (
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/lsp/defs"
	"github.com/gx-org/gx/lsp/position"
	"github.com/gx-org/gx/lsp/testdata"
	lsptesting "github.com/gx-org/gx/lsp/testing"
)

// irAtToken returns the IR object at targetSubstr in the unique line of file containing lineSubstr.
func irAtToken(t *testing.T, file *ir.File, lineSubstr, targetSubstr string) ir.IR {
	t.Helper()
	line, col := lsptesting.CursorAt(t, testdata.FS, file, lineSubstr, targetSubstr)
	return position.At(file, line, col)
}

// locate returns the location of def formatted as file:line:column-line:column, or an empty string
// if the location is unknown.
func locate(file *ir.File, def ir.IR) string {
	loc := defs.Locate(file, def)
	if loc == nil {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d-%d:%d", loc.File.Name(), loc.Start.Line, loc.Start.Column, loc.End.Line, loc.End.Column)
}

func TestLocate(t *testing.T) {
	file := lsptesting.BuildPackage(t, testdata.FS, "main.gx").File("main.gx")
	tests := []struct {
		line, token, want string
	}{
		{`import "math"`, `"math"`, "main.gx:3:8-3:14"},
		{"const UntypedConst = 7", "UntypedConst", "main.gx:5:7-5:19"},
		{"var StaticScalar int32", "StaticScalar", "main.gx:17:5-17:17"},
		{"var localVar int32", "localVar", "main.gx:79:6-79:14"},
		{"localVar = 1", "localVar", "main.gx:79:6-79:14"},
		{"a, b := pair(p.A)", "b :=", "main.gx:81:5-81:6"},
		{"a, b = pair(b)", "a,", "main.gx:81:2-81:3"},
		{"inferred := [...]float32{1.0, 2.0}", "inferred", "main.gx:87:2-87:10"},
		{"for idx := range StaticScalar {", "idx", "main.gx:114:6-114:9"},
		{"type Vec2 [2]float32", "Vec2", "main.gx:20:6-20:21"},
		{"type Pair struct {", "Pair", "main.gx:22:6-24:2"},
		{"A, B float32", "B", "main.gx:23:5-23:6"},
		{"type Box[T any] struct {", "T any", "main.gx:30:10-30:11"},
		{"func (b Box[U]) Get() U {", "U]", "main.gx:38:13-38:14"},
		{"func Exercise(p Pair, arr [2][3]float32) float32 {", "p Pair", "main.gx:77:15-77:16"},
		{"fnLit := func(v float32) float32 {", "v float32", "main.gx:104:16-104:17"},
		{"package test", "package", ""},
		{"const UntypedConst = 7", "7", ""},
	}
	for _, tc := range tests {
		def := irAtToken(t, file, tc.line, tc.token)
		if got := locate(file, def); got != tc.want {
			t.Errorf("Locate(%T at %q in %q) = %q, want %q", def, tc.token, tc.line, got, tc.want)
		}
	}
	if got := locate(file, nil); got != "" {
		t.Errorf("Locate(file, nil) = %q, want no location", got)
	}
}

func TestLocateInOtherFile(t *testing.T) {
	pkg := lsptesting.BuildPackage(t, testdata.FS, "multifile_a.gx", "multifile_b.gx")
	fileA, fileB := pkg.File("multifile_a.gx"), pkg.File("multifile_b.gx")
	tests := []struct {
		declFile, refFile *ir.File
		line, token, want string
	}{
		{fileA, fileB, "func HelperA() int32 {", "HelperA", "multifile_a.gx:7:1-9:2"},
		{fileA, fileB, "type Counter struct {", "Counter", "multifile_a.gx:3:6-5:2"},
		{fileA, fileB, "N int32", "N", "multifile_a.gx:4:2-4:3"},
		// Parameters are located in the file declaring them, whatever the file referring to them.
		{fileB, fileA, "func (c Counter) Next() int32 {", "c Counter", "multifile_b.gx:3:7-3:8"},
	}
	for _, tc := range tests {
		def := irAtToken(t, tc.declFile, tc.line, tc.token)
		if got := locate(tc.refFile, def); got != tc.want {
			t.Errorf("Locate(%s, %T at %q in %q) = %q, want %q", tc.refFile.Name(), def, tc.token, tc.line, got, tc.want)
		}
	}
}

func TestLocateInImportedPackage(t *testing.T) {
	fsys := fstest.MapFS{
		"imported.gx": {Data: []byte("package test\n\nimport \"shape\"\n\nfunc ReadDType(s shape.Shape) shape.DType {\n\treturn s.DType\n}\n")},
	}
	file := lsptesting.BuildPackage(t, fsys, "imported.gx").File("imported.gx")
	shapeType := file.Imports[0].Package.Decls.TypeByName("Shape")
	if shapeType == nil {
		t.Fatal("type Shape not found in package shape")
	}
	shapeStruct, ok := shapeType.Underlying.Val().(*ir.StructType)
	if !ok {
		t.Fatalf("underlying type of shape.Shape = %T, want *ir.StructType", shapeType.Underlying.Val())
	}
	dtypeField := shapeStruct.Fields.Fields()[0]
	tests := []struct {
		def  ir.IR
		want string
	}{
		{shapeType, "shape/shape.gx:27:6-30:2"},
		{dtypeField, "shape/shape.gx:28:2-28:7"},
	}
	for _, tc := range tests {
		if got := locate(file, tc.def); got != tc.want {
			t.Errorf("Locate(imported.gx, %T) = %q, want %q", tc.def, got, tc.want)
		}
	}
}

func TestLocateInStandardLibrary(t *testing.T) {
	file := lsptesting.BuildPackage(t, testdata.FS, "stdlib.gx").File("stdlib.gx")
	tests := []struct {
		line, token, want string
	}{
		// Function with a GX body.
		{"src := rand.NewSource(42)", "NewSource", "rand/rand.gx:24:1-32:2"},
		// Function declared in GX and implemented in Go.
		{"return math.Abs(x)", "Abs", "math/math.gx:52:1-52:49"},
		// Function without GX source code.
		{"final := control.While(", "While", ""},
	}
	for _, tc := range tests {
		got := irAtToken(t, file, tc.line, tc.token)
		ref, ok := got.(ir.WithStore)
		if !ok {
			t.Errorf("IR at %q in %q = %T, want an ir.WithStore", tc.token, tc.line, got)
			continue
		}
		def := ref.Store()
		if got := locate(file, def); got != tc.want {
			t.Errorf("Locate(stdlib.gx, %T %s) = %q, want %q", def, tc.token, got, tc.want)
		}
	}
}
