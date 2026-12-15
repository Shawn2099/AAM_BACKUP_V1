package config

import "strings"

// Path cleaning (P314). A person types or pastes a path: with or without a closing slash, with forward
// slashes, with the quotes of Explorer's "Copy as path", or without the two backslashes of a network path.
// These functions turn such input into the one form that Validate accepts. They are pure and are used only
// where a value comes in (dashboard Settings, the setup answers), never when the config file is loaded.
//
// Rules for every function:
//   - A value that Validate accepts already is returned unchanged (also its letter case). So a save of an
//     unchanged page never shows a change that the person did not make.
//   - Cleaning twice gives the same value as cleaning once.
//   - The cleaning never makes a path that Validate refuses look valid by guessing: "..", a drive path in the
//     NAS field and characters that a folder name cannot have stay, and Validate refuses them with its text.

// CleanSourcePath cleans a typed source folder: E:/Data/, "E:\Data\", E: and E:\\Data become E:\Data or E:\.
func CleanSourcePath(s string) string {
	s = trimQuotes(s)
	if validSourcePath(s) {
		return s
	}
	if len(s) < 2 || s[1] != ':' || !isASCIILetter(s[0]) {
		return s // not a drive path: Validate says what is wrong
	}
	if len(s) > 2 && s[2] != '\\' && s[2] != '/' {
		return s // E:Data is relative to the drive's current folder: refused, not guessed
	}
	parts := splitPath(s[2:], `\/`)
	return s[:2] + `\` + strings.Join(parts, `\`)
}

// CleanNASPath cleans a typed NAS folder: //nas/share/, "\\nas\share\", \nas\share and nas\share become
// \\nas\share. A drive path (E:\x) is not turned into a network path.
func CleanNASPath(s string) string {
	s = trimQuotes(s)
	if s == "" || validUNC(s) {
		return s
	}
	if len(s) >= 2 && s[1] == ':' {
		return s
	}
	parts := splitPath(s, `\/`)
	if len(parts) == 0 {
		return s
	}
	return `\\` + strings.Join(parts, `\`)
}

// CleanCloudPrefix cleans a typed folder in the cloud storage: /backups/client1/ and backups\client1 become
// backups/client1. A value that is valid already keeps any double slash: in the cloud storage a//b is a
// different folder from a/b.
func CleanCloudPrefix(s string) string {
	s = strings.TrimSpace(s)
	if validPrefix(s) {
		return s
	}
	return strings.Join(splitPath(s, `\/`), "/")
}

// CleanFilePath cleans a typed or pasted file path: only the spaces and Explorer's quotes are removed.
func CleanFilePath(s string) string {
	return trimQuotes(s)
}

// trimQuotes removes the spaces around s and one pair of double quotes around it ("Copy as path").
func trimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// splitPath splits s at any of the separators and drops the empty parts, so doubled and closing separators go.
func splitPath(s, seps string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(seps, r) })
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
