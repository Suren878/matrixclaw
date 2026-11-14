package main

import (
	"fmt"

	"example.com/table/format"
)

func main() {
	fmt.Println(format.Table([][]string{{"name", "qty"}, {"tea", "2"}, {"cups", "10"}}))
}
