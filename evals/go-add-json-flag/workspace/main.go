// Command users lists the users in users.csv.
package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"os"
)

type user struct {
	Name, Role string
}

func main() {
	users, err := load("users.csv")
	if err != nil {
		log.Fatal(err)
	}
	for _, u := range users {
		fmt.Printf("%s (%s)\n", u.Name, u.Role)
	}
}

func load(path string) ([]user, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	users := make([]user, 0, len(records))
	for _, record := range records {
		users = append(users, user{Name: record[0], Role: record[1]})
	}
	return users, nil
}
