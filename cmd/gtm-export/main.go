// Command gtm-export writes Terraform configuration and import blocks for every
// object in an existing Google Tag Manager workspace. It does not change GTM.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/1keiuu/terraform-provider-google-tag-manager/internal/provider"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run() error {
	workspace := flag.String("workspace", "", "workspace path: accounts/<id>/containers/<id>/workspaces/<id> (required)")
	output := flag.String("out", ".", "directory to write the configuration to; existing files are never overwritten")
	requestRate := flag.Float64("requests-per-second", 0, "maximum request rate (default: the provider default, 0.25)")
	flag.Parse()
	if *workspace == "" || flag.NArg() != 0 {
		flag.Usage()
		return fmt.Errorf("set -workspace and no positional arguments")
	}
	if *requestRate < 0 {
		return fmt.Errorf("-requests-per-second must not be negative")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	files, err := provider.ExportWorkspace(ctx, provider.ExportOptions{
		Version:           "gtm-export",
		Workspace:         *workspace,
		RequestsPerSecond: *requestRate,
		Logf: func(format string, arguments ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", arguments...)
		},
	})
	if err != nil {
		return err
	}
	if err := provider.WriteExport(*output, files); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Wrote %d files to %s. They contain GTM values in plain text; check them for secrets before committing.\n", len(files), *output)
	if _, ok := files["gtm_imports.tf"]; ok {
		fmt.Fprintln(os.Stderr, "After \"terraform apply\" has imported the objects, delete gtm_imports.tf: while it exists, removing a resource from the configuration fails.")
	}
	return nil
}
