package main

import (
	"fmt"
	"log"

	"example.com/jobs/jobs"
)

func main() {
	if err := jobs.Run("report"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("stored: report")
}
