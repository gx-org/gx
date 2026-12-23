package packager_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gx-org/gx/internal/cmd/packager"
)

func runPackager(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := packager.Cmd()
	cmd.SilenceUsage = true
	cmd.SetArgs(append([]string{}, args...))
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	return stderr.String(), err
}

func checkGenerated(t *testing.T, path string, wants ...string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", path, err)
	}
	for _, want := range wants {
		if !strings.Contains(string(got), want) {
			t.Errorf("%s missing %q:\n%s", path, want, got)
		}
	}
}

func TestPackagerCmd(t *testing.T) {
	if packager.Cmd().Flags().Lookup("gx_import_path") != nil {
		outDir := filepath.Join(t.TempDir(), "out")
		stderr, err := runPackager(t,
			"--gx_import_path=example.com/test/mypkg", "--go_package_name=mypkg_gx",
			"--target_folder="+outDir, "--target_name=mypkg_gx.go",
			"--gx_files=b.gx,a.gx", "--gx_deps=example.com/dep_gx",
		)
		if err != nil {
			t.Fatalf("gx packager failed: %v\n%s", err, stderr)
		}
		checkGenerated(t, filepath.Join(outDir, "mypkg_gx.go"),
			"package mypkg_gx", "//go:embed a.gx b.gx",
			`_ "example.com/dep_gx"`, `embedpkg.RegisterPackage("example.com/test/mypkg", Build)`)
		if stderr, err := runPackager(t); err == nil || !strings.HasPrefix(stderr, "gx packager: ") {
			t.Errorf("missing flags: got err=%v stderr=%q, want error with prefix %q", err, stderr, "gx packager: ")
		}
		return
	}
	modDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(modDir, "foo"), 0755); err != nil {
		t.Fatal(err)
	}
	for rel, src := range map[string]string{
		"go.mod":   "module example.com/testmod\n\ngo 1.24\n",
		"foo/a.gx": "package foo\n\nfunc A() int32 { return 1 }\n",
	} {
		if err := os.WriteFile(filepath.Join(modDir, rel), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(modDir)
	if stderr, err := runPackager(t, "--gx_package=example.com/testmod/foo"); err != nil {
		t.Fatalf("gx packager failed: %v\n%s", err, stderr)
	}
	checkGenerated(t, filepath.Join(modDir, "foo", "foo.go"),
		"package foo", "//go:embed a.gx", `embedpkg.RegisterPackage("example.com/testmod/foo", Build)`)
}
