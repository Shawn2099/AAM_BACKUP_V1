package main

import (
	"os"

	"aam/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args))
}
