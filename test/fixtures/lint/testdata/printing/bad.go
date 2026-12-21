package printing

import "fmt"

func f() {
	fmt.Println("x")    // want forbidigo
	fmt.Printf("%d", 1) // want forbidigo
	println("x")        // want forbidigo
}
