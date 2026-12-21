package genbind_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gx-org/gx/internal/cmd/genbind"
)

const (
	testModule = "example.com/testmod"
	testPkg    = "example.com/testmod/hello"
	testGoMod  = "module " + testModule + "\n\ngo 1.24\n"
	testGXSrc  = `package hello

func Add(x, y float32) float32 {
	return x + y
}
`
)

// runGenbind executes the genbind command with the given arguments.
// It returns what the command printed on the standard output.
func runGenbind(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := genbind.Cmd()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	// Always pass a non-nil slice: cobra parses os.Args if the arguments are nil.
	cmd.SetArgs(append([]string{}, args...))
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	err := cmd.Execute()
	return stdout.String(), err
}

// writeModule writes go.mod and files into a new temporary directory and returns it.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(testGoMod), 0644); err != nil {
		t.Fatalf("writing go.mod: %v", err)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatalf("creating directory for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}
	return dir
}

// collectFiles walks root and returns all regular files mapped by their base name.
func collectFiles(root string) (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		base := filepath.Base(path)
		if _, exists := files[base]; exists {
			return fmt.Errorf("duplicate generated file %q at %s", base, path)
		}
		files[base] = string(data)
		return nil
	})
	return files, err
}

func TestGenerateCWD(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantFiles map[string][]string
	}{
		{
			name: "default_go",
			args: []string{testPkg},
			wantFiles: map[string][]string{
				"hello_go_gx.go": {
					"package hello_go_gx",
					"handle *PackageHandle",
					"Add",
				},
			},
		},
		{
			name: "explicit_go",
			args: []string{"--language=go", testPkg},
			wantFiles: map[string][]string{
				"hello_go_gx.go": {
					"package hello_go_gx",
					"handle *PackageHandle",
					"Add",
				},
			},
		},
		{
			name: "explicit_cc",
			args: []string{"--language=cc", testPkg},
			wantFiles: map[string][]string{
				"hello.h": {
					"class HelloIR",
					"class Hello",
				},
				"hello.cc": {
					"HelloIR::Load",
					"HelloIR::BuildFor",
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			modDir := writeModule(t, map[string]string{
				"hello/hello.gx": testGXSrc,
			})
			t.Chdir(modDir)
			stdout, err := runGenbind(t, tc.args...)
			if err != nil {
				t.Fatalf("gx genbind %s returned unexpected error: %v", strings.Join(tc.args, " "), err)
			}
			if stdout != "" {
				t.Errorf("gx genbind %s stdout = %q, want empty", strings.Join(tc.args, " "), stdout)
			}
			gxdepsDir := filepath.Join(modDir, "gxdeps")
			gotFiles, err := collectFiles(gxdepsDir)
			if err != nil {
				t.Fatalf("collectFiles(%q) failed: %v", gxdepsDir, err)
			}
			if len(gotFiles) != len(tc.wantFiles) {
				t.Errorf("gx genbind %s generated %d file(s) (%v), want %d (%v)",
					strings.Join(tc.args, " "), len(gotFiles), slices.Sorted(maps.Keys(gotFiles)),
					len(tc.wantFiles), slices.Sorted(maps.Keys(tc.wantFiles)))
			}
			for base, wantSnippets := range tc.wantFiles {
				content, ok := gotFiles[base]
				if !ok {
					t.Errorf("gx genbind %s did not generate %q under %s", strings.Join(tc.args, " "), base, gxdepsDir)
					continue
				}
				for _, snippet := range wantSnippets {
					if !strings.Contains(content, snippet) {
						t.Errorf("generated %s does not contain %q:\n%s", base, snippet, content)
					}
				}
			}
		})
	}
}

func TestGenerateModfile(t *testing.T) {
	modDir := writeModule(t, map[string]string{
		"hello/hello.gx": testGXSrc,
	})
	workDir := t.TempDir()
	t.Chdir(workDir)

	args := []string{"--modfile=" + modDir, testPkg}
	stdout, err := runGenbind(t, args...)
	if err != nil {
		t.Fatalf("gx genbind %s returned unexpected error: %v", strings.Join(args, " "), err)
	}
	if stdout != "" {
		t.Errorf("gx genbind %s stdout = %q, want empty", strings.Join(args, " "), stdout)
	}
	gxdepsDir := filepath.Join(modDir, "gxdeps")
	gotFiles, err := collectFiles(gxdepsDir)
	if err != nil {
		t.Fatalf("collectFiles(%q) failed: %v", gxdepsDir, err)
	}
	content, ok := gotFiles["hello_go_gx.go"]
	if !ok {
		t.Fatalf("gx genbind %s did not generate hello_go_gx.go under %s", strings.Join(args, " "), gxdepsDir)
	}
	for _, snippet := range []string{"package hello_go_gx", "handle *PackageHandle", "Add"} {
		if !strings.Contains(content, snippet) {
			t.Errorf("generated hello_go_gx.go does not contain %q:\n%s", snippet, content)
		}
	}
	if _, err := os.Stat(filepath.Join(workDir, "gxdeps")); !os.IsNotExist(err) {
		t.Errorf("gx genbind %s unexpectedly created gxdeps in working directory %s (stat err = %v)", strings.Join(args, " "), workDir, err)
	}
}

func TestErrors(t *testing.T) {
	modDir := writeModule(t, map[string]string{
		"bad/bad.gx": "package bad\n\nfunc F( {\n",
	})
	emptyDir := t.TempDir()
	t.Chdir(emptyDir)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "no_argument",
			want: "accepts 1 arg(s), received 0",
		},
		{
			name: "too_many_arguments",
			args: []string{testPkg, testPkg},
			want: "accepts 1 arg(s), received 2",
		},
		{
			name: "unknown_language",
			args: []string{"--language=rust", testPkg},
			want: `cannot create bindings for language "rust": no binder available; available binders are [cc go]`,
		},
		{
			name: "missing_go_mod_cwd",
			args: []string{testPkg},
			want: "go.mod not found",
		},
		{
			name: "missing_go_mod_flag",
			args: []string{"--modfile=" + emptyDir, testPkg},
			want: "go.mod not found",
		},
		{
			name: "unknown_package",
			args: []string{"--modfile=" + modDir, "example.com/other/pkg"},
			want: "cannot find an importer for example.com/other/pkg",
		},
		{
			name: "missing_package_dir",
			args: []string{"--modfile=" + modDir, "example.com/testmod/missing"},
			want: "no such file or directory",
		},
		{
			name: "invalid_package_syntax",
			args: []string{"--modfile=" + modDir, "example.com/testmod/bad"},
			want: "expected",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout, err := runGenbind(t, tc.args...)
			if err == nil {
				t.Fatalf("gx genbind %s: got no error, want an error containing %q", strings.Join(tc.args, " "), tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("gx genbind %s: got error:\n%s\nwant an error containing %q", strings.Join(tc.args, " "), err, tc.want)
			}
			if stdout != "" {
				t.Errorf("gx genbind %s stdout = %q, want empty", strings.Join(tc.args, " "), stdout)
			}
		})
	}
}
