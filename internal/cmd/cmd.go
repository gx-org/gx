// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package cmd is the root package for all the commands of the GX command.
package cmd

import (
	"github.com/spf13/cobra"
	"github.com/gx-org/gx/internal/cmd/debug"
	"github.com/gx-org/gx/internal/cmd/genbind"
	"github.com/gx-org/gx/internal/cmd/gxfmt"
	"github.com/gx-org/gx/internal/cmd/gxrun"
	"github.com/gx-org/gx/internal/cmd/impgo"
	"github.com/gx-org/gx/internal/cmd/packager"
)

// newRootCmd returns a new root command with all its subcommands.
// A new command is created for every execution so that no state (e.g. flag
// values) is shared between executions.
func newRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "gx",
		Short:         "GX language command",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	rootCmd.SetErrPrefix("gx:")
	rootCmd.PersistentFlags().BoolVarP(&debug.Debug, "debug", "d", false, "print debug information")
	rootCmd.AddCommand(genbind.Cmd())
	rootCmd.AddCommand(gxfmt.Cmd())
	rootCmd.AddCommand(gxrun.Cmd())
	rootCmd.AddCommand(impgo.Cmd())
	rootCmd.AddCommand(packager.Cmd())
	return rootCmd
}

// Execute executes the root command.
func Execute() error {
	return newRootCmd().Execute()
}
