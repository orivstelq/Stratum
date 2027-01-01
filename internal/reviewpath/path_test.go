package reviewpath

import (
	"strings"
	"testing"
)

func TestPortableRelativePaths(t *testing.T) {
	for _, name := range []string{"stratum.toml", "nested/schema.json", ".env", "config-1/with_underscore.yml"} {
		if !Valid(name) {
			t.Errorf("valid staged path rejected: %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "/absolute.toml", "../parent.toml", "a/../b", "a//b", "a/./b", "a\\b", "trailing.", "white space", "é.json", "a\x00b", strings.Repeat("a/", 33) + "b", strings.Repeat("a", 256)} {
		if Valid(name) {
			t.Errorf("ambiguous or unsupported staged path accepted: %q", name)
		}
	}
}
