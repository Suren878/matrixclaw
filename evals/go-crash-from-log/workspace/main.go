package main

import (
	"fmt"
	"log"
	"os"

	"example.com/service/config"
)

func main() {
	f, err := os.Open("service.conf")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	values, err := config.Parse(f)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("listening on", values["port"])
}
