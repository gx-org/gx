package pkginfo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/cobra"
	"github.com/gx-org/gx/build/module"
	"github.com/gx-org/gx/golang/packager/goembed"
	"github.com/gx-org/gx/golang/packager/pkginfo"
)

type packageInfoSnapshot struct {
	GoPackageName string
	GXPackageName string
	GXPackagePath string
	GXPackage     string
	Embed         []string
	Dependencies  []string
	TargetFile    string
}

func snapshotPackageInfo(info goembed.PackageInfo) packageInfoSnapshot {
	return packageInfoSnapshot{
		GoPackageName: info.GoPackageName(),
		GXPackageName: info.GXPackageName(),
		GXPackagePath: info.GXPackagePath(),
		GXPackage:     info.GXPackage(),
		Embed:         info.Embed(),
		Dependencies:  info.Dependencies(),
		TargetFile:    info.TargetFile(),
	}
}

func writeTestModule(t *testing.T, modName string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	goMod := "module " + modName + "\n\ngo 1.24\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatalf("os.WriteFile(go.mod) failed: %v", err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("os.WriteFile(%q) failed: %v", full, err)
		}
	}
	return dir
}

func newParsedCmd(t *testing.T, args []string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "packager"}
	pkginfo.RegisterFlags(cmd)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("cmd.ParseFlags(%q) failed: %v", args, err)
	}
	return cmd
}

func TestRegisterFlags(t *testing.T) {
	cmd := &cobra.Command{Use: "packager"}
	pkginfo.RegisterFlags(cmd)

	if f := cmd.Flags().Lookup("gx_package"); f == nil {
		t.Errorf("RegisterFlags(cmd) did not register flag %q", "gx_package")
	}
}

func TestBuildPackageInfoFromCmd(t *testing.T) {
	dir := writeTestModule(t, "example.com/testmod", map[string]string{
		"sub/mypkg/b.gx": `package mypkg

import (
	"math"
	"example.com/testmod/depb"
)

func B() float32 {
	return math.Sin(float32(1))
}
`,
		"sub/mypkg/a.gx": `package mypkg

import (
	"example.com/testmod/depb"
	"example.com/testmod/depa"
)

func A() float32 {
	return float32(1)
}
`,
		"sub/mypkg/notes.txt":       "ignored non-gx file\n",
		"sub/mypkg/nested/other.gx": "package nested\n",
	})
	t.Chdir(dir)

	args := []string{"--gx_package=example.com/testmod/sub/mypkg"}
	cmd := newParsedCmd(t, args)
	info, err := pkginfo.BuildPackageInfoFromCmd(cmd)
	if err != nil {
		t.Fatalf("BuildPackageInfoFromCmd(%q) unexpected error: %v", args, err)
	}

	want := packageInfoSnapshot{
		GoPackageName: "mypkg",
		GXPackageName: "mypkg",
		GXPackagePath: "example.com/testmod/sub",
		GXPackage:     "example.com/testmod/sub/mypkg",
		Embed:         []string{"a.gx", "b.gx"},
		Dependencies:  []string{"example.com/testmod/depa", "example.com/testmod/depb"},
		TargetFile:    filepath.Join(dir, "sub", "mypkg") + "/mypkg.go",
	}
	if diff := cmp.Diff(want, snapshotPackageInfo(info)); diff != "" {
		t.Errorf("BuildPackageInfoFromCmd(%q) mismatch (-want +got):\n%s", args, diff)
	}
}

func TestBuildPackageInfoFromCmd_MultiModuleIsolation(t *testing.T) {
	dirA := writeTestModule(t, "example.com/moda", map[string]string{
		"alpha/alpha.gx": `package alpha

import "example.com/moda/dep1"

func F() float32 {
	return float32(1)
}
`,
	})
	dirB := writeTestModule(t, "example.com/modb", map[string]string{
		"beta/beta.gx": `package beta

import "example.com/modb/dep2"

func G() float32 {
	return float32(2)
}
`,
	})

	t.Chdir(dirA)
	argsA := []string{"--gx_package=example.com/moda/alpha"}
	infoA, err := pkginfo.BuildPackageInfoFromCmd(newParsedCmd(t, argsA))
	if err != nil {
		t.Fatalf("first BuildPackageInfoFromCmd(%q) unexpected error: %v", argsA, err)
	}

	t.Chdir(dirB)
	argsB := []string{"--gx_package=example.com/modb/beta"}
	infoB, err := pkginfo.BuildPackageInfoFromCmd(newParsedCmd(t, argsB))
	if err != nil {
		t.Fatalf("second BuildPackageInfoFromCmd(%q) unexpected error: %v", argsB, err)
	}

	wantA := packageInfoSnapshot{
		GoPackageName: "alpha",
		GXPackageName: "alpha",
		GXPackagePath: "example.com/moda",
		GXPackage:     "example.com/moda/alpha",
		Embed:         []string{"alpha.gx"},
		Dependencies:  []string{"example.com/moda/dep1"},
		TargetFile:    filepath.Join(dirA, "alpha") + "/alpha.go",
	}
	wantB := packageInfoSnapshot{
		GoPackageName: "beta",
		GXPackageName: "beta",
		GXPackagePath: "example.com/modb",
		GXPackage:     "example.com/modb/beta",
		Embed:         []string{"beta.gx"},
		Dependencies:  []string{"example.com/modb/dep2"},
		TargetFile:    filepath.Join(dirB, "beta") + "/beta.go",
	}

	if diff := cmp.Diff(wantA, snapshotPackageInfo(infoA)); diff != "" {
		t.Errorf("first BuildPackageInfoFromCmd(%q) mismatch (-want +got):\n%s", argsA, diff)
	}
	if diff := cmp.Diff(wantB, snapshotPackageInfo(infoB)); diff != "" {
		t.Errorf("second BuildPackageInfoFromCmd(%q) mismatch (-want +got):\n%s", argsB, diff)
	}
}

func TestLoad(t *testing.T) {
	dir := writeTestModule(t, "example.com/loadmod", map[string]string{
		"pkg/one.gx": `package pkg

import "example.com/loadmod/helper"

func One() float32 {
	return float32(1)
}
`,
		"pkg/two.gx": `package pkg

func Two() float32 {
	return float32(2)
}
`,
	})
	mod, err := module.New(dir)
	if err != nil {
		t.Fatalf("module.New(%q) unexpected error: %v", dir, err)
	}

	const gxPkg = "example.com/loadmod/pkg"
	info, err := pkginfo.Load(mod, gxPkg)
	if err != nil {
		t.Fatalf("Load(mod, %q) unexpected error: %v", gxPkg, err)
	}

	want := packageInfoSnapshot{
		GoPackageName: "pkg",
		GXPackageName: "pkg",
		GXPackagePath: "example.com/loadmod",
		GXPackage:     gxPkg,
		Embed:         []string{"one.gx", "two.gx"},
		Dependencies:  []string{"example.com/loadmod/helper"},
		TargetFile:    filepath.Join(dir, "pkg") + "/pkg.go",
	}
	if diff := cmp.Diff(want, snapshotPackageInfo(info)); diff != "" {
		t.Errorf("Load(mod, %q) mismatch (-want +got):\n%s", gxPkg, diff)
	}

	wantSrcs := []string{
		filepath.Join(dir, "pkg", "one.gx"),
		filepath.Join(dir, "pkg", "two.gx"),
	}
	if diff := cmp.Diff(wantSrcs, info.SourceFiles()); diff != "" {
		t.Errorf("Load(mod, %q).SourceFiles() mismatch (-want +got):\n%s", gxPkg, diff)
	}
}

func TestBuildPackageInfoFromCmd_UnregisteredFlag(t *testing.T) {
	cmd := &cobra.Command{Use: "packager"}
	got, err := pkginfo.BuildPackageInfoFromCmd(cmd)
	if err == nil {
		t.Fatalf("BuildPackageInfoFromCmd(unregistered cmd) = (%+v, nil), want error", got)
	}
	if got != nil {
		t.Errorf("BuildPackageInfoFromCmd(unregistered cmd) info = %+v, want nil", got)
	}
}

func TestBuildPackageInfoFromCmd_MissingGoMod(t *testing.T) {
	t.Chdir(t.TempDir())
	args := []string{"--gx_package=example.com/nomod/pkg"}
	cmd := newParsedCmd(t, args)
	got, err := pkginfo.BuildPackageInfoFromCmd(cmd)
	if err == nil {
		t.Fatalf("BuildPackageInfoFromCmd(%q) without go.mod = (%+v, nil), want error", args, got)
	}
	if wantErr := "go.mod"; !strings.Contains(err.Error(), wantErr) {
		t.Errorf("BuildPackageInfoFromCmd(%q) error = %q, want substring %q", args, err.Error(), wantErr)
	}
	if got != nil {
		t.Errorf("BuildPackageInfoFromCmd(%q) info = %+v, want nil", args, got)
	}
}

func TestBuildPackageInfoFromCmd_Errors(t *testing.T) {
	dir := writeTestModule(t, "example.com/testmod", map[string]string{
		"badpkg/broken.gx": "package badpkg\n\nimport (\n",
	})
	t.Chdir(dir)

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "empty_gx_package",
			args:    []string{"--gx_package="},
			wantErr: "no import path given",
		},
		{
			name:    "unset_gx_package",
			wantErr: "no import path given",
		},
		{
			name:    "outside_module_package",
			args:    []string{"--gx_package=other.example.com/pkg"},
			wantErr: "does not belong",
		},
		{
			name:    "missing_package_directory",
			args:    []string{"--gx_package=example.com/testmod/missing"},
			wantErr: "cannot list GX package source files",
		},
		{
			name:    "invalid_gx_syntax",
			args:    []string{"--gx_package=example.com/testmod/badpkg"},
			wantErr: "cannot extract import",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newParsedCmd(t, tc.args)
			got, err := pkginfo.BuildPackageInfoFromCmd(cmd)
			if err == nil {
				t.Fatalf("BuildPackageInfoFromCmd(%q) = (%+v, nil), want error", tc.args, got)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("BuildPackageInfoFromCmd(%q) error = %q, want substring %q", tc.args, err.Error(), tc.wantErr)
			}
			if got != nil {
				t.Errorf("BuildPackageInfoFromCmd(%q) info = %+v, want nil", tc.args, got)
			}
		})
	}
}
