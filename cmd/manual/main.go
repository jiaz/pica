// Command manual validates docs/manual chapters and builds the static /manual
// documentation pages for pica.flintwright.com.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jiaz/pica/internal/manual"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	sub := os.Args[1]
	args := os.Args[2:]
	var err error
	switch sub {
	case "check":
		err = runCheck(args)
	case "site":
		err = runSite(args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "manual %s: %v\n", sub, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: manual <check|site> [flags]")
}

func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	in := fs.String("in", filepath.Join("docs", "manual"), "path to docs/manual")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return manual.CheckDir(*in)
}

func runSite(args []string) error {
	fs := flag.NewFlagSet("site", flag.ContinueOnError)
	in := fs.String("in", filepath.Join("docs", "manual"), "path to docs/manual")
	out := fs.String("out", filepath.Join("site", "manual"), "output directory for /manual pages")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return manual.GenerateSite(*in, *out)
}
