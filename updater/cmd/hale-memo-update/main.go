// Command hale-memo-update fetches the newest Memo, and with `use` puts it in the place of
// the one of the image. The README says what it prints.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Hale-Linux/memo-package/updater/update"
)

// source is the address of the manifest, set by the Makefile. {arch} stands for the
// kind of processor.
var source string

func main() {
	root := flag.String("root", "/", "the system to work on")
	from := flag.String("source", source, "https address of the manifest")
	flag.Parse()
	if !filepath.IsAbs(*root) || flag.NArg() > 1 || flag.NArg() == 1 && flag.Arg(0) != "use" {
		fmt.Fprintln(os.Stderr, "usage: hale-memo-update [--root DIR] [--source URL] [use]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	u := update.New(*root, *from, os.Stdout)
	run := u.Fetch
	if flag.NArg() == 1 {
		run = u.Use
	}
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "hale-memo-update:", err)
		os.Exit(1)
	}
}
