package contracts

import "regexp"

var userIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

// ValidUserID checks the ID supplied by the surrounding infrastructure.
func ValidUserID(id string) bool { return userIDPattern.MatchString(id) }
