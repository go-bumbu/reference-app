// Package cmd is the command line of the application: the cobra commands that load the config, wire the modules
// and run the servers.
package cmd

import (
	"fmt"
	"os"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/go-bumbu/reference-app/app/metainfo"
)

// Execute runs the command line with the arguments of the process, and exits with status 1 on an error.
func Execute() {
	if err := rootCmd().Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

const appName = "refapp" // TODO replace the app name

func rootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   appName,
		Short: appName + " short description",
		// a runtime error (bad config, port in use) is not a usage error:
		// don't print the usage, and let Execute print the error once.
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, _ error) error {
		_ = cmd.Help()
		return nil
	})

	cmd.AddCommand(
		serverCmd(),
		seedCmd(),
		versionCmd(),
	)

	return cmd
}

func versionCmd() *cobra.Command {
	cmd := cobra.Command{
		Use:   "version",
		Short: "print version and build information",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("Version: %s\n", metainfo.Version)
			fmt.Printf("Build date: %s\n", metainfo.BuildTime)
			fmt.Printf("Commit sha: %s\n", metainfo.ShaVer)
			fmt.Printf("Compiler: %s\n", runtime.Version())
		},
	}
	return &cmd
}
