package main

import (
	"fmt"

	"aam/internal/buildinfo"
)

func main() {
	fmt.Println(buildinfo.String())
}
