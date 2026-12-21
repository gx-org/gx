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

// Package genbind implements the command to generate bindings for a GX package.
package genbind

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/importers/localfs"
	"github.com/gx-org/gx/golang/binder"
	"github.com/gx-org/gx/stdlib"
)

const (
	commandName  = "genbind"
	modfileFlag  = "modfile"
	languageFlag = "language"
)

// Cmd returns the implementation of the genbind command.
func Cmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   commandName + " [flags] <gx_package>",
		Short: "Generate bindings for a GX package",
		Long: `Generate bindings for a GX package.

The package is built from the Go module containing go.mod (found from --modfile
or the current working directory) and bindings are written under the module's
gxdeps directory.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
	cmd.Flags().String(modfileFlag, "", "folder containing go.mod")
	cmd.Flags().String(languageFlag, "go", "language for which to generate the bindings")
	return cmd
}

func run(cmd *cobra.Command, args []string) error {
	cmd.SetErrPrefix("gx " + cmd.Name() + ":")
	modfile, err := cmd.Flags().GetString(modfileFlag)
	if err != nil {
		return err
	}
	language, err := cmd.Flags().GetString(languageFlag)
	if err != nil {
		return err
	}
	if _, ok := binder.Binders[language]; !ok {
		return fmt.Errorf("cannot create bindings for language %q: no binder available; available binders are %v", language, slices.Sorted(maps.Keys(binder.Binders)))
	}
	localImporter, err := localfs.New(modfile)
	if err != nil {
		return fmt.Errorf("cannot create local importer: %w", err)
	}
	bld := builder.New(
		stdlib.Importer(),
		localImporter,
	)
	pkg, err := bld.Build(args[0])
	if err != nil {
		return err
	}
	rootFolder := filepath.Join(localImporter.Module().OSPath(""), "gxdeps")
	return binder.Bind(language, rootFolder, pkg.IR())
}
