package validators

import "testing"

func TestRequireNotBlank(t *testing.T) {
	if err := RequireNotBlank("name", "forge"); err != nil {
		t.Errorf("expected a normal value to pass, got %v", err)
	}
	if err := RequireNotBlank("name", "   "); err == nil {
		t.Error("expected a blank value to fail")
	}
}

func TestRequireMaxLength(t *testing.T) {
	if err := RequireMaxLength("name", "abc", 3); err != nil {
		t.Errorf("expected exactly max length to pass, got %v", err)
	}
	if err := RequireMaxLength("name", "abcd", 3); err == nil {
		t.Error("expected a value over max length to fail")
	}
}

func TestRequireSimpleName(t *testing.T) {
	validNames := []string{"forge", "my-project", "project-2", "2fast"}
	for _, name := range validNames {
		if err := RequireSimpleName("name", name); err != nil {
			t.Errorf("expected %q to be valid, got %v", name, err)
		}
	}

	invalidNames := []string{"My-Project", "-starts-with-dash", "has space", "under_score", ""}
	for _, name := range invalidNames {
		if err := RequireSimpleName("name", name); err == nil {
			t.Errorf("expected %q to be invalid", name)
		}
	}
}

func TestRequireNoWhitespace(t *testing.T) {
	if err := RequireNoWhitespace("api key", "sk-or-v1-abc"); err != nil {
		t.Errorf("expected a value without spaces to pass, got %v", err)
	}
	for _, value := range []string{"sk-or v1", "sk-or\tv1", "sk-or-v1\n", "sk\r"} {
		if err := RequireNoWhitespace("api key", value); err == nil {
			t.Errorf("expected %q to fail", value)
		}
	}
}
