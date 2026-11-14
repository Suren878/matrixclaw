package inventory

import "strings"

// Report lists every Item of the store and the total value.
func Report(s *Store) string {
	var b strings.Builder
	sum := 0
	for _, item := range s.Items() {
		b.WriteString(item.String() + "\n")
		sum += item.Total()
	}
	b.WriteString("total " + cents(sum))
	return b.String()
}
