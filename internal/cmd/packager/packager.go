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

// Package packager implements the command to package GX source files into a Go library.
package packager

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gx-org/gx/golang/packager/pkginfo"
	"github.com/spf13/cobra"
	"github.com/gx-org/gx/golang/packager/goembed"
)

const commandName = "packager"

// Cmd returns the implementation of the packager command.
func Cmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   commandName,
		Short: "Package GX files into a Go library",
		Long: `Package GX files into a Go library.

It takes GX source files from a given GX package and creates a Go package
with all the GX files embedded in it, along with a Build function to build
an intermediate representation of the GX package given a builder.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
	pkginfo.RegisterFlags(cmd)
	return cmd
}

func run(cmd *cobra.Command, _ []string) (err error) {
	cmd.SetErrPrefix(fmt.Sprintf("gx %s:", cmd.Name()))
	pkgInfo, err := pkginfo.BuildPackageInfoFromCmd(cmd)
	if err != nil {
		return err
	}
	targetPath := pkgInfo.TargetFile()
	if err := os.MkdirAll(filepath.Dir(targetPath), os.ModePerm); err != nil {
		return err
	}
	w, err := os.Create(targetPath)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := w.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	return goembed.Write(w, pkgInfo)
}
