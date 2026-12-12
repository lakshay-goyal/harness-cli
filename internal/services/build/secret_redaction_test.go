package build

import "testing"

func TestRedactSecretValuesHidesLongerValuesFirstAndSkipsTinyOnes(t *testing.T) {
	output := RedactSecretValues("token abcdef and abc and ab", []string{"abc", "abcdef", "ab"})

	if output != "token [REDACTED] and [REDACTED] and ab" {
		t.Fatalf("output = %q", output)
	}
}

func TestRedactSecretValuesWithoutValuesKeepsTheText(t *testing.T) {
	output := RedactSecretValues("nothing to hide", nil)

	if output != "nothing to hide" {
		t.Fatalf("output = %q", output)
	}
}
