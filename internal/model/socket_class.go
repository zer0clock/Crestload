package model

import "strings"

// LocalSocketClass identifies a generator-side socket resource failure.
const LocalSocketClass = "local_socket"

// IsLocalSocketClass accepts the native class and protocol operation prefixes.
func IsLocalSocketClass(class string) bool {
	return class == LocalSocketClass || strings.HasSuffix(class, "_"+LocalSocketClass)
}
