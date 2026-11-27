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
