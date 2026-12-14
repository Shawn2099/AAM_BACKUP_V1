package password

// Rules of user names, and of a user's password where they need the name. Pure, like the rest of the package.

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// UserNameMaxLength is the maximum user name length in runes.
const UserNameMaxLength = 40

// DummyHash is a valid PHC string with the parameters of Hash that belongs to no password. A sign-in for a name
// that does not exist verifies against it, so it takes the same time as a wrong password.
const DummyHash = "$argon2id$v=19$m=65536,t=3,p=2$QUFNIGR1bW15IHNhbHQhIQ$QUFNIGR1bW15IGtleSwgbm8gcGFzc3dvcmQgaGFzaCE"

var (
	// ErrNameLength means the user name is empty or longer than UserNameMaxLength characters.
	ErrNameLength = errors.New("The name must have 1 to 40 characters.")
	// ErrNameChars means the user name has a character that is not permitted.
	ErrNameChars = errors.New("The name can have only letters, digits, spaces and the characters . - _ '")
	// ErrPasswordIsName means the new password is the user name.
	ErrPasswordIsName = errors.New("The password must not be the same as the name.")
)

// CheckUserName validates a user name and returns it trimmed. Letters of every script are permitted, with the
// combining marks that belong to them (Malayalam vowel signs are marks, not letters). Control characters are
// refused everywhere, at the ends too.
func CheckUserName(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", ErrNameChars
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrNameChars
		}
	}
	trimmed := strings.TrimSpace(name)
	if n := utf8.RuneCountInString(trimmed); n < 1 || n > UserNameMaxLength {
		return "", ErrNameLength
	}
	afterLetter := false // a mark is permitted only after a letter or after another mark of it
	for _, r := range trimmed {
		switch {
		case unicode.IsLetter(r):
			afterLetter = true
		case unicode.IsMark(r) && afterLetter:
		case unicode.IsDigit(r), r == ' ', r == '.', r == '-', r == '_', r == '\'':
			afterLetter = false
		default:
			return "", ErrNameChars
		}
	}
	return trimmed, nil
}

// NameKey is the form of a user name that must be unique: trimmed and in lower case.
func NameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// CheckNotName refuses a password that is the user name, without regard to case or outer spaces.
func CheckNotName(pw, name string) error {
	if strings.EqualFold(strings.TrimSpace(pw), strings.TrimSpace(name)) {
		return ErrPasswordIsName
	}
	return nil
}
