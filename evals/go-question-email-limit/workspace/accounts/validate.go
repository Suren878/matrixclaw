package accounts

import (
	"errors"
	"strings"
	"unicode/utf8"
)

func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return errors.New("bad name")
	}
	return nil
}

func checkAddress(addr string) error {
	local, domain, ok := strings.Cut(addr, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") {
		return errors.New("bad email")
	}
	if utf8.RuneCountInString(addr) > maxAddressLen {
		return errors.New("email too long")
	}
	return nil
}
