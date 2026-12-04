package env

import (
	"strings"
	"testing"
)

func FuzzExpandEnv(f *testing.F) {
	f.Add("")
	f.Add("plain/path without variables")
	f.Add("%HOME%/$HOME")

	f.Fuzz(func(t *testing.T, input string) {
		got := ExpandEnv(input)
		if !strings.ContainsAny(input, "%$") && got != input {
			t.Fatalf("ExpandEnv(%q) = %q, want input unchanged", input, got)
		}
	})
}
