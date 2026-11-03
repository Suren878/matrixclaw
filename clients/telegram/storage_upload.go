package telegram

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// safeStorageFileName is the last element of name, in Unicode NFC so that the
// path a model types back matches.
func safeStorageFileName(name string) string {
	name = norm.NFC.String(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Trim(name, "/")
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	parts := strings.Split(name, "/")
	name = strings.TrimSpace(parts[len(parts)-1])
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}
