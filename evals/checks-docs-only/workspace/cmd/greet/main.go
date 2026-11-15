// Command greet prints a greeting.
package main

import (
	"flag"
	"fmt"

	"example.com/greet/greet"
)

func main() {
	who := flag.String("who", "", "whom to greet (default: the world)")
	flag.Parse()
	fmt.Println(greet.Hello(*who))
}
