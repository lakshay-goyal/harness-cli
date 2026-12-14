package deploy_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// liveProbeNodeTestRunID is the run id the real-node probe is given.
const liveProbeNodeTestRunID = "run-20261209T100000-0a1b2c"

// T31 (R06, R09, R10, R16; spec E12, E13): the x_posting project compiled with the real templates has src/probe.ts;
// with a connectors.json that has no command for google-sheets, `node src/probe.ts` exits 1 and prints one report
// line that Go decodes strictly: status failed, every read node error, and no file under .forge/. Skipped when
// node ≥ 22.18 is missing.
func TestCompiledProjectProbeEntryPrintsAValidReportWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	target := newRealTypeScriptTargetForTest(t)
	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), storage.NewLocalFileStore(projectFolder))
	if err != nil {
		t.Fatalf("expected the x_posting spec to compile, got %v", err)
	}
	if !typeScriptGoldenContains(result.Files, "src/probe.ts") || !typeScriptGoldenContains(result.Files, "src/runtime/probe.ts") {
		t.Fatalf("expected src/probe.ts and src/runtime/probe.ts in the compiled project, got %v", result.Files)
	}
	if err := os.WriteFile(filepath.Join(projectFolder, "connectors.json"), []byte(`{"schema_version":1,"connectors":{}}`), 0o600); err != nil {
		t.Fatalf("could not write connectors.json: %v", err)
	}

	stdout, stderr, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/probe.ts", "--run-id", liveProbeNodeTestRunID, "--connectors-from", projectFolder)

	if exitCode != 1 {
		t.Fatalf("expected exit 1 (status failed), got %d\nstdout:\n%s\nstderr:\n%s", exitCode, stdout, stderr)
	}
	report, err := deploy.DecodeLiveProbeReport([]byte(stdout), liveProbeNodeTestRunID, nil)
	if err != nil {
		t.Fatalf("expected a report Go accepts, got %v\nstdout:\n%s", err, stdout)
	}
	if report.Status != deploymodels.LiveProbeStatusFailed || report.SpecHash != typeScriptTargetTestHash || len(report.Nodes) != 1 {
		t.Fatalf("expected status failed for the one read node, got %+v", report)
	}
	readNode := report.Nodes[0]
	if readNode.NodeID != "next_post" || readNode.Connector != "google-sheets" || readNode.Operation != "read_rows" || readNode.Status != deploymodels.LiveProbeNodeError || readNode.ErrorCode != "connector_not_configured" {
		t.Errorf("expected next_post google-sheets.read_rows error connector_not_configured, got %+v", readNode)
	}
	if strings.Count(strings.TrimSpace(stdout), "\n") != 0 {
		t.Errorf("expected exactly one stdout line, got %q", stdout)
	}
	if _, statError := os.Stat(filepath.Join(projectFolder, ".forge")); !errors.Is(statError, fs.ErrNotExist) {
		t.Errorf("expected no .forge folder written by the probe, got %v", statError)
	}
}
