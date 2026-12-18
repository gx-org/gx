package localfs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/importers/localfs"
	"github.com/gx-org/gx/stdlib"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
		}
	}
	return dir
}

func writeFakeGo(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "go")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", path, err)
	}
	return dir
}

func TestLocalModuleBuildWithoutGo(t *testing.T) {
	modDir := writeFiles(t, map[string]string{
		"go.mod":               "module example.com/localmod\n\ngo 1.24\n\nrequire example.com/extmod v0.1.0\n",
		"localpkg/localpkg.gx": "package localpkg\n\nfunc Answer() int32 { return 42 }\n",
	})
	tests := []struct {
		name    string
		pathEnv string
	}{
		{name: "empty_path", pathEnv: ""},
		{name: "failing_go_on_path", pathEnv: writeFakeGo(t, "#!/bin/sh\nexit 42\n")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.pathEnv)
			t.Setenv("GOMODCACHE", "")

			imp, err := localfs.New(modDir)
			if err != nil {
				t.Fatalf("localfs.New(%q) unexpected error: %v", modDir, err)
			}
			bld := builder.New(stdlib.Importer(), imp)
			pkg, err := bld.Build("example.com/localmod/localpkg")
			if err != nil {
				t.Fatalf("bld.Build(%q) unexpected error: %v", "example.com/localmod/localpkg", err)
			}
			if pkg.IR().FindFunc("Answer") == nil {
				t.Errorf("pkg.IR().FindFunc(%q) = nil, want non-nil", "Answer")
			}
		})
	}
}

func TestExternalDependencyViaGOMODCACHE(t *testing.T) {
	cacheDir := writeFiles(t, map[string]string{
		"example.com/extmod@v0.1.0/extpkg/extpkg.gx": "package extpkg\n\nfunc Value() int32 { return 7 }\n",
	})
	modDir := writeFiles(t, map[string]string{
		"go.mod":           "module example.com/localmod\n\ngo 1.24\n\nrequire example.com/extmod v0.1.0\n",
		"useext/useext.gx": "package useext\n\nimport \"example.com/extmod/extpkg\"\n\nfunc Use() int32 { return extpkg.Value() }\n",
	})
	tests := []struct {
		name    string
		pathEnv string
	}{
		{name: "without_go_on_path", pathEnv: ""},
		{name: "gomodcache_precedes_go_env", pathEnv: writeFakeGo(t, "#!/bin/sh\nexit 42\n")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.pathEnv)
			t.Setenv("GOMODCACHE", cacheDir)

			imp, err := localfs.New(modDir)
			if err != nil {
				t.Fatalf("localfs.New(%q) unexpected error: %v", modDir, err)
			}
			bld := builder.New(stdlib.Importer(), imp)
			pkg, err := bld.Build("example.com/localmod/useext")
			if err != nil {
				t.Fatalf("bld.Build(%q) unexpected error: %v", "example.com/localmod/useext", err)
			}
			if pkg.IR().FindFunc("Use") == nil {
				t.Errorf("pkg.IR().FindFunc(%q) = nil, want non-nil", "Use")
			}
		})
	}
}

func TestGoEnvFallback(t *testing.T) {
	cacheDir := writeFiles(t, map[string]string{
		"example.com/extmod@v0.1.0/extpkg/extpkg.gx": "package extpkg\n\nfunc Value() int32 { return 7 }\n",
	})
	modDir := writeFiles(t, map[string]string{
		"go.mod":           "module example.com/localmod\n\ngo 1.24\n\nrequire example.com/extmod v0.1.0\n",
		"useext/useext.gx": "package useext\n\nimport \"example.com/extmod/extpkg\"\n\nfunc Use() int32 { return extpkg.Value() }\n",
	})

	t.Run("parses_gomodcache", func(t *testing.T) {
		t.Setenv("PATH", writeFakeGo(t, fmt.Sprintf("#!/bin/sh\nprintf \"GOMODCACHE='%s'\\n\"\n", cacheDir)))
		t.Setenv("GOMODCACHE", "")

		imp, err := localfs.New(modDir)
		if err != nil {
			t.Fatalf("localfs.New(%q) unexpected error: %v", modDir, err)
		}
		bld := builder.New(stdlib.Importer(), imp)
		pkg, err := bld.Build("example.com/localmod/useext")
		if err != nil {
			t.Fatalf("bld.Build(%q) unexpected error: %v", "example.com/localmod/useext", err)
		}
		if pkg.IR().FindFunc("Use") == nil {
			t.Errorf("pkg.IR().FindFunc(%q) = nil, want non-nil", "Use")
		}
	})

	t.Run("missing_go_errors_and_caches_failure", func(t *testing.T) {
		t.Setenv("PATH", "")
		t.Setenv("GOMODCACHE", "")

		imp, err := localfs.New(modDir)
		if err != nil {
			t.Fatalf("localfs.New(%q) unexpected error: %v", modDir, err)
		}
		bld := builder.New(stdlib.Importer(), imp)
		_, err = imp.Import(bld, "example.com/extmod/extpkg")
		if err == nil {
			t.Fatalf("imp.Import(%q) succeeded, want error when go is missing", "example.com/extmod/extpkg")
		}
		// Subsequent imports reuse the cached error recorded by sync.Once.
		_, err2 := imp.Import(bld, "example.com/extmod/extpkg")
		if err2 == nil || err2.Error() != err.Error() {
			t.Errorf("second imp.Import error = %v, want %v", err2, err)
		}
	})
}

func TestConcurrentExternalDependencyResolution(t *testing.T) {
	const workers = 16
	cacheDir := writeFiles(t, map[string]string{
		"example.com/extmod@v0.1.0/extpkg/extpkg.gx": "package extpkg\n\nfunc Value() int32 { return 7 }\n",
	})
	modDir := writeFiles(t, map[string]string{
		"go.mod":           "module example.com/localmod\n\ngo 1.24\n\nrequire example.com/extmod v0.1.0\n",
		"useext/useext.gx": "package useext\n\nimport \"example.com/extmod/extpkg\"\n\nfunc Use() int32 { return extpkg.Value() }\n",
	})
	callsFile := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv("PATH", writeFakeGo(t, fmt.Sprintf("#!/bin/sh\nprintf 'called\\n' >> '%s'\nprintf \"GOMODCACHE='%s'\\n\"\n", callsFile, cacheDir)))
	t.Setenv("GOMODCACHE", "")

	imp, err := localfs.New(modDir)
	if err != nil {
		t.Fatalf("localfs.New(%q) unexpected error: %v", modDir, err)
	}

	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			bld := builder.New(stdlib.Importer(), imp)
			_, errs[idx] = bld.Build("example.com/localmod/useext")
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("worker %d: bld.Build unexpected error: %v", i, err)
		}
	}
	calls, err := os.ReadFile(callsFile)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", callsFile, err)
	}
	if got, want := string(calls), "called\n"; got != want {
		t.Errorf("go invocation log = %q, want %q", got, want)
	}
}
