package main

import (
	"os"

	"github.com/rddnv/wefto/internal/cli"
)

// version can be set at build time with -ldflags '-X main.version=VERSION'.
var version = "dev"

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version))
}
