package adapters_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	adapters "harness_cli/internal/adapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// setupWriteFakeNode puts a shell program named node on PATH that plays the helper side of the handshake.
func setupWriteFakeNode(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts are not run on Windows")
	}
	fakeBin := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeBin, "node"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatalf("write fake node: %v", err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// setupWriteHelperEntry creates the fake TypeScript helper entry and returns its sidecar home.
func setupWriteHelperEntry(t *testing.T) string {
	t.Helper()
	sidecarHome := t.TempDir()
	entry := filepath.Join(sidecarHome, "typescript", "bin", "forge-sidecar.mjs")
	if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("// fake helper\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return sidecarHome
}

type setupNodeChecker struct {
	version string
}

func (checker *setupNodeChecker) CheckNodeVersion(context.Context) (string, error) {
	return checker.version, nil
}

// F12: ReadHello starts the helper with ANTHROPIC_* and OPENROUTER_API_KEY blanked, so the check holds no key.
func TestSetupHelperReadHelloStartsWithoutModelKeys(t *testing.T) {
	sidecarHome := setupWriteHelperEntry(t)
	envFile := filepath.Join(t.TempDir(), "env.txt")
	t.Setenv("SETUP_HELPER_ENV_FILE", envFile)
	t.Setenv("ANTHROPIC_API_KEY", "secret-anthropic")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "secret-token")
	t.Setenv("ANTHROPIC_BASE_URL", "https://example.test")
	t.Setenv("OPENROUTER_API_KEY", "secret-openrouter")
	setupWriteFakeNode(t, `printf 'ANTHROPIC_API_KEY=%s\nANTHROPIC_AUTH_TOKEN=%s\nANTHROPIC_BASE_URL=%s\nOPENROUTER_API_KEY=%s\n' "$ANTHROPIC_API_KEY" "$ANTHROPIC_AUTH_TOKEN" "$ANTHROPIC_BASE_URL" "$OPENROUTER_API_KEY" > "$SETUP_HELPER_ENV_FILE"
IFS= read -r line
printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocol_version":1,"language":"typescript","sdk_version":"0.3.332","capabilities":["agent.run"]}}'
IFS= read -r line
exit 0
`)
	environment := adapters.NewSetupHelperEnvironment(types.CoreConfig{Core: config.CoreSidecarTypeScript},
		types.SidecarConfig{Home: sidecarHome, HandshakeTimeout: 5 * time.Second}, "0.3.332", "0.2.189", testutil.DiscardLogger())

	hello, err := environment.ReadHello(context.Background(), 8*time.Second)

	if err != nil {
		t.Fatalf("ReadHello: %v", err)
	}
	if hello.SDKVersion != "0.3.332" || len(hello.Capabilities) != 1 || hello.Capabilities[0] != "agent.run" {
		t.Errorf("hello = %+v, want SDK version and agent.run", hello)
	}
	content, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		_, value, found := strings.Cut(line, "=")
		if !found || value != "" {
			t.Errorf("helper environment line = %q, want an empty value", line)
		}
	}
}

// F12: ReadHello gives up after the timeout through the sidecar client.
func TestSetupHelperReadHelloTimesOut(t *testing.T) {
	sidecarHome := setupWriteHelperEntry(t)
	setupWriteFakeNode(t, `/bin/sleep 30`)
	environment := adapters.NewSetupHelperEnvironment(types.CoreConfig{Core: config.CoreSidecarTypeScript},
		types.SidecarConfig{Home: sidecarHome, HandshakeTimeout: 5 * time.Second}, "0.3.332", "0.2.189", testutil.DiscardLogger())

	startedAt := time.Now()
	_, err := environment.ReadHello(context.Background(), time.Second)

	if err == nil {
		t.Fatal("ReadHello returned nil error for a silent helper")
	}
	if time.Since(startedAt) > 5*time.Second {
		t.Errorf("ReadHello took %v, want the 1s timeout", time.Since(startedAt))
	}
}

// F12 + validator: a real helper timeout makes the service item unknown with a fix.
func TestSetupCheckWithRealHelperTimeoutIsUnknown(t *testing.T) {
	sidecarHome := setupWriteHelperEntry(t)
	setupWriteFakeNode(t, `/bin/sleep 30`)
	environment := adapters.NewSetupHelperEnvironment(types.CoreConfig{Core: config.CoreSidecarTypeScript},
		types.SidecarConfig{Home: sidecarHome, HandshakeTimeout: 5 * time.Second}, "0.3.332", "0.2.189", testutil.DiscardLogger())
	service := shared.NewSetupCheckService(types.SetupCheckDependencies{
		LoginService:   testutil.LoggedInLoginService(),
		PythonFinder:   &testutil.FakePythonFinder{},
		NodeChecker:    &setupNodeChecker{version: "v26.8.1"},
		Helper:         environment,
		HelperTimeout:  time.Second,
		ProcessRunner:  testutil.NewFakeProcessRunner(),
		ProgramCommand: "/opt/forge/bin/forge",
		Logger:         testutil.DiscardLogger(),
	})

	items := service.Check(context.Background())

	item := setupFindItem(t, items, types.SetupItemHelperSDK)
	if item.Status != types.SetupStatusUnknown || !strings.Contains(item.Found, "1s") || item.Fix == "" {
		t.Errorf("helper_sdk = %+v, want unknown with a fix after timeout", item)
	}
}

func setupFindItem(t *testing.T, items []types.SetupCheckItem, name string) types.SetupCheckItem {
	t.Helper()
	for _, item := range items {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("no item %q in %+v", name, items)
	return types.SetupCheckItem{}
}

// F3 + F12: repair commands always single-quote the real folder and escape every shell metacharacter.
func TestSetupHelperRepairCommandQuotesShellMetacharacters(t *testing.T) {
	home := filepath.Join(t.TempDir(), "with $HOME `id` ; & ( ) ' quote")
	folder := filepath.Join(home, "typescript")
	quoted := "'" + strings.ReplaceAll(folder, "'", "'\\''") + "'"
	environment := adapters.NewSetupHelperEnvironment(types.CoreConfig{Core: config.CoreSidecarTypeScript},
		types.SidecarConfig{Home: home}, "0.3.332", "0.2.189", testutil.DiscardLogger())

	command, err := environment.RepairCommand()

	if err != nil {
		t.Fatalf("RepairCommand: %v", err)
	}
	if command != "cd "+quoted+" && npm ci" {
		t.Errorf("RepairCommand = %q, want %q", command, "cd "+quoted+" && npm ci")
	}
}

// F5: the helper SDK pins in versions.json match the packages the two sidecars install.
func TestHelperPinsMatchSidecarPackages(t *testing.T) {
	var versions types.FrameworkVersions
	if err := json.Unmarshal(assets.FrameworkVersionsJSON, &versions); err != nil {
		t.Fatalf("versions.json: %v", err)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	packageJSON, err := os.ReadFile(filepath.Join(root, "sidecars", "typescript", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	pyproject, err := os.ReadFile(filepath.Join(root, "sidecars", "python", "pyproject.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(packageJSON), `"@anthropic-ai/claude-agent-sdk": "`+versions.Frameworks["agent-sdk"].Version+`"`) {
		t.Errorf("TypeScript sidecar package pin does not match versions.json agent-sdk version %q", versions.Frameworks["agent-sdk"].Version)
	}
	pythonPin := versions.Frameworks["agent-sdk-python"].Version
	if pythonPin == "" || !strings.Contains(string(pyproject), "claude-agent-sdk=="+pythonPin) {
		t.Errorf("Python sidecar pyproject does not match versions.json agent-sdk-python version %q", pythonPin)
	}
}
