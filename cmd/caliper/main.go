// Command caliper is the suite's architecture analyzer.
package main

import (
	"os"

	"github.com/orchard-suite/caliper/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr)) }
