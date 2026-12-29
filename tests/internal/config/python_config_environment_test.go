package config_test

import (
	"slices"
	"strings"
	"testing"

	config "harness_cli/internal/config"
)

// T5 (S01-103, S01-149): PYTHONPATH and VIRTUAL_ENV of the user's shell can load other packages, so the load check
// never gets them, even when they are set.
func TestLoadPythonConfigNeverPassesPythonPathOrVirtualEnv(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("PYTHONPATH", "/users/stuff")
	t.Setenv("VIRTUAL_ENV", "/users/venv")
	t.Setenv(config.PythonCommandEnvName, "")

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, entry := range pythonConfig.CheckEnvironment {
		if strings.HasPrefix(entry, "PYTHONPATH=") || strings.HasPrefix(entry, "VIRTUAL_ENV=") {
			t.Errorf("the check environment must not hold %q", entry)
		}
	}
}

// SI-6: on Windows a step finds the home folder and the folder for temporary files only through these variables, so its
// step test needs them as much as the finished product does.
func TestLoadPythonConfigPassesTheWindowsFoldersToChecks(t *testing.T) {
	names := []string{"SYSTEMROOT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PATHEXT", "TEMP", "TMP"}
	for _, name := range names {
		t.Setenv(name, "folder of "+name)
	}

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, name := range names {
		if !slices.Contains(pythonConfig.CheckEnvironment, name+"=folder of "+name) {
			t.Errorf("expected %s in %q", name, pythonConfig.CheckEnvironment)
		}
	}
}

// FORGE_PYTHON_COMMAND is a forced choice only when it is set: the default python3 must not stop the search for a
// Python that fits.
func TestLoadPythonConfigForcesOnlyASetCommand(t *testing.T) {
	for value, wantForced := range map[string]string{"": "", "  ": "", "/opt/python3.12": "/opt/python3.12"} {
		t.Setenv(config.PythonCommandEnvName, value)

		pythonConfig, err := config.LoadPythonConfig()

		if err != nil || pythonConfig.ForcedCommand != wantForced {
			t.Errorf("value %q: forced %q, err %v; want %q", value, pythonConfig.ForcedCommand, err, wantForced)
		}
	}
}

// Installed packages can run code and pip settings can move them out of the project, so neither keys nor those
// settings reach the installer.
func TestLoadPythonConfigInstallEnvironmentHasNoKeysAndNoOtherTarget(t *testing.T) {
	for _, name := range []string{"OPENROUTER_API_KEY", "PIP_USER", "PIP_TARGET", "PYTHONPATH", "VIRTUAL_ENV"} {
		t.Setenv(name, "x")
	}
	t.Setenv("HTTPS_PROXY", "http://proxy:8080")

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	joined := "\n" + strings.Join(pythonConfig.InstallEnvironment, "\n") + "\n"
	for _, name := range []string{"OPENROUTER_API_KEY", "PIP_USER", "PIP_TARGET", "PYTHONPATH", "VIRTUAL_ENV"} {
		if strings.Contains(joined, "\n"+name+"=") {
			t.Errorf("the installer must not get %s", name)
		}
	}
	if !strings.Contains(joined, "\nHTTPS_PROXY=http://proxy:8080\n") {
		t.Errorf("the installer needs the user's proxy, got %q", joined)
	}
}

// F15: the short start loads every installed package and needs no network. It gets neither the proxy nor the package
// index, which may hold a password, and it keeps its compiled files, so the next start is faster.
func TestLoadPythonConfigStartEnvironmentHasNoNetworkSettings(t *testing.T) {
	networkNames := []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "PIP_INDEX_URL", "UV_INDEX_URL", "UV_DEFAULT_INDEX", "SSL_CERT_FILE"}
	for _, name := range append([]string{"OPENROUTER_API_KEY", "PYTHONPATH", "VIRTUAL_ENV"}, networkNames...) {
		t.Setenv(name, "https://user:password@example")
	}
	t.Setenv("HOME", "/home/me")
	t.Setenv("SYSTEMROOT", `C:\Windows`)

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	joined := "\n" + strings.Join(pythonConfig.StartEnvironment, "\n") + "\n"
	if strings.Contains(joined, "password") || strings.Contains(joined, "PYTHONDONTWRITEBYTECODE") {
		t.Errorf("the short start gets %q, want no network setting and no key", joined)
	}
	for _, want := range []string{"HOME=/home/me", `SYSTEMROOT=C:\Windows`} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Errorf("the short start gets %q, want %s", joined, want)
		}
	}
}
