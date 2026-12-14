package web

// Plain words for refused form values. A page never shows the text of an internal error.

import (
	"errors"
	"fmt"

	"aam/internal/password"
)

// passwordWords is the sentence for a refused password or user name.
func passwordWords(err error) string {
	switch {
	case errors.Is(err, password.ErrTooShort):
		return fmt.Sprintf("The password is too short. Type at least %d characters.", password.PasswordMinLength)
	case errors.Is(err, password.ErrTooLong):
		return "The password is too long. Type a shorter password."
	case errors.Is(err, password.ErrControlChar):
		return "The password cannot contain tabs, line breaks or other control characters."
	case errors.Is(err, password.ErrNameLength), errors.Is(err, password.ErrNameChars),
		errors.Is(err, password.ErrPasswordIsName):
		return err.Error() // already a sentence for the reader
	}
	return "AAM Backup cannot use this value. Type it again."
}

// fieldOf is the input of a refused account or user form, so that the sentence also shows next to it.
func fieldOf(reason, passwordField string) string {
	switch reason {
	case "":
		return ""
	case msgMismatch, "The two new passwords are not the same.":
		return "confirm"
	case "The current password is wrong.":
		return "current"
	case password.ErrNameLength.Error(), password.ErrNameChars.Error(), msgNameTaken:
		return "name"
	}
	return passwordField
}
