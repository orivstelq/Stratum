package reviewpath

import (
	"io/fs"
	"strings"
)

// Valid defines the portable, unambiguous path subset accepted
// in staged trees. Original trusted-local path semantics are unaffected.
func Valid(name string) bool {
	if name == "." || len(name) > 1024 || !fs.ValidPath(name) {
		return false
	}
	parts := strings.Split(name, "/")
	if len(parts) > 32 {
		return false
	}
	for _, part := range parts {
		if len(part) > 255 || strings.HasSuffix(part, ".") {
			return false
		}
		for _, ch := range part {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' || ch == '.') {
				return false
			}
		}
	}
	return true
}
