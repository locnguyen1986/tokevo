package serviceaccount

import "regexp"

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)

func ValidName(s string) bool {
	return namePattern.MatchString(s)
}
