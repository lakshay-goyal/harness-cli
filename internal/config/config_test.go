package config

import "testing"

func TestLoadUsesDefaultsWhenNothingIsSet(t *testing.T) {
	t.Setenv(ForgeDirectoryEnvName, "")
	t.Setenv(LogLevelEnvName, "")

	appConfig, err := Load()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if appConfig.ForgeDirectory != DefaultForgeDirectory {
		t.Errorf("expected forge directory %q, got %q", DefaultForgeDirectory, appConfig.ForgeDirectory)
	}
	if appConfig.LogLevel != DefaultLogLevel {
		t.Errorf("expected log level %q, got %q", DefaultLogLevel, appConfig.LogLevel)
	}
}

func TestLoadReadsEnvironmentVariables(t *testing.T) {
	t.Setenv(ForgeDirectoryEnvName, "/tmp/my-forge")
	t.Setenv(LogLevelEnvName, "debug")

	appConfig, err := Load()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if appConfig.ForgeDirectory != "/tmp/my-forge" {
		t.Errorf("expected forge directory from env, got %q", appConfig.ForgeDirectory)
	}
	if appConfig.LogLevel != "debug" {
		t.Errorf("expected log level from env, got %q", appConfig.LogLevel)
	}
}

func TestLoadRejectsUnknownLogLevel(t *testing.T) {
	t.Setenv(LogLevelEnvName, "loud")

	_, err := Load()

	if err == nil {
		t.Fatal("expected an error for an unknown log level, got nil")
	}
}
