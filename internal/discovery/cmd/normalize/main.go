// Command normalize reads a discovery document on standard input and writes
// its canonical form, as produced by discovery.Normalize, to standard output.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/1keiuu/terraform-provider-google-tag-manager/internal/discovery"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "normalize:", err)
		os.Exit(1)
	}
	normalized, err := discovery.Normalize(data)
	if err != nil {
		fmt.Fprintln(os.Stderr, "normalize:", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(normalized); err != nil {
		fmt.Fprintln(os.Stderr, "normalize:", err)
		os.Exit(1)
	}
}
