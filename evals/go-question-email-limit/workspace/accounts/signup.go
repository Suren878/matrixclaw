// Package accounts registers users.
package accounts

// User is a registered user.
type User struct {
	Name, Email, Bio string
}

// Signup validates u and returns it ready to store.
func Signup(u User) (User, error) {
	if err := checkName(u.Name); err != nil {
		return User{}, err
	}
	if err := checkAddress(u.Email); err != nil {
		return User{}, err
	}
	if len(u.Bio) > maxBioLen {
		u.Bio = u.Bio[:maxBioLen]
	}
	return u, nil
}
