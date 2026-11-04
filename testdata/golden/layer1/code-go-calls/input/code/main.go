// Command fixture calls parse.Unsafe, which a test record names as
// vulnerable. It imports render too, but never calls render.Unsafe.
package main

import (
	"fmt"

	"example.com/vulnlib/parse"
	"example.com/vulnlib/render"
)

func main() {
	fmt.Println(parse.Unsafe("x"), render.Safe("y"))
}
