package main

import (
	"fmt"

	"github.com/code-with-amitk/knowverse/internal/buildinfo"
)

func main() {
	fmt.Println(buildinfo.String())
}
