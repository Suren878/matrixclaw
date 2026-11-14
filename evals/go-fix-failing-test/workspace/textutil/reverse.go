// Package textutil holds small string helpers.
package textutil

// Reverse returns s with its characters in reverse order.
func Reverse(s string) string {
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

// IsPalindrome reports whether s reads the same both ways.
func IsPalindrome(s string) bool {
	return s == Reverse(s)
}
