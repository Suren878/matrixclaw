// Package greet builds greetings.
package greet

// Hello greets who, or the world when who is empty.
func Hello(who string) string {
	if who == "" {
		who = "world"
	}
	return "Hello, " + who + "!"
}
