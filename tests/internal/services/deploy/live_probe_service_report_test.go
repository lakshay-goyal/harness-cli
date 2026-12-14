package deploy_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
)

// liveProbeReportFakeKey is a fake key-shaped value; S13's scanner must redact it from every detail.
const liveProbeReportFakeKey = "sk-ant-FAKE-0000-NOT-A-REAL-KEY-0000"

// liveProbeReportWith returns the passed next_post report line with one JSON fragment replaced.
func liveProbeReportWith(t *testing.T, oldText string, newText string) string {
	t.Helper()

	line := liveProbeMustReportLine(t, liveProbeTestRunID, deploymodels.LiveProbeStatusPassed, []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows")})
	if !strings.Contains(line, oldText) {
		t.Fatalf("the report line %s has no %q to replace", line, oldText)
	}
	return strings.Replace(line, oldText, newText, 1)
}

// liveProbeReportOfNodes returns a report line of the given status and nodes for the fixture run id.
func liveProbeReportOfNodes(t *testing.T, status string, nodes ...deploymodels.LiveProbeNodeResult) string {
	t.Helper()

	return liveProbeMustReportLine(t, liveProbeTestRunID, status, nodes)
}

// T16 (R16, R32, §4.6; spec E17, E18; finder E33, E41–E45): decodeLiveProbeReport accepts only a strict, consistent
// report; the Go R08 rule matches the TypeScript one; through ProbeLive every refused report is ErrLiveProbeRunFailed
// with its reason, saves nothing, and carries only the last redacted `forge probe: ` stderr line as detail.
func TestDecodeLiveProbeReportRefusesBadOrInconsistentReports(t *testing.T) {
	t.Run("a valid report decodes, trailing whitespace allowed", func(t *testing.T) {
		line := liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed,
			liveProbeOKNode("next_post", "google-sheets", "read_rows"),
			liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeScopeMissing, "unauthorized", 403))

		report, err := deploy.DecodeLiveProbeReport([]byte(line+"\n  \n\t\n"), liveProbeTestRunID, []string{"next_post", "fetch_mentions"})

		if err != nil {
			t.Fatalf("expected the report accepted, got %v", err)
		}
		if report.SchemaVersion != 1 || report.RunID != liveProbeTestRunID || report.SpecHash != liveProbeTestSpecHash || report.Version != liveProbeTestVersion || report.Status != deploymodels.LiveProbeStatusFailed {
			t.Errorf("unexpected report header %+v", report)
		}
		if len(report.Nodes) != 2 || report.Nodes[1].NodeID != "fetch_mentions" || report.Nodes[1].HTTPStatus != 403 || report.Nodes[1].ErrorCode != "unauthorized" || report.Nodes[0].LatencyMilliseconds != 412 {
			t.Errorf("unexpected nodes %+v", report.Nodes)
		}
	})

	statusCases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{name: "empty", statuses: []string{}, want: deploymodels.LiveProbeStatusNoReadNodes},
		{name: "ok + skipped", statuses: []string{"ok", "skipped"}, want: deploymodels.LiveProbeStatusIncomplete},
		{name: "ok + error", statuses: []string{"ok", "error"}, want: deploymodels.LiveProbeStatusFailed},
		{name: "skipped + write_refused", statuses: []string{"skipped", "write_refused"}, want: deploymodels.LiveProbeStatusFailed},
		{name: "auth_failed", statuses: []string{"auth_failed"}, want: deploymodels.LiveProbeStatusFailed},
		{name: "scope_missing", statuses: []string{"scope_missing"}, want: deploymodels.LiveProbeStatusFailed},
		{name: "all ok", statuses: []string{"ok", "ok"}, want: deploymodels.LiveProbeStatusPassed},
	}
	for _, statusCase := range statusCases {
		t.Run("overall "+statusCase.name, func(t *testing.T) {
			nodes := []deploymodels.LiveProbeNodeResult{}
			for _, status := range statusCase.statuses {
				nodes = append(nodes, deploymodels.LiveProbeNodeResult{Status: status})
			}

			status := deploy.OverallLiveProbeStatus(nodes)

			if status != statusCase.want {
				t.Errorf("expected %s, got %s", statusCase.want, status)
			}
		})
	}

	refusedCases := []struct {
		name      string
		stdout    func(t *testing.T) string
		requested []string
	}{
		{name: "E17 an extra field", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"schema_version":1`, `"schema_version":1,"extra":1`)
		}},
		{name: "E17 two JSON lines", stdout: func(t *testing.T) string {
			t.Helper()

			line := liveProbeReportWith(t, `"version"`, `"version"`)
			return line + "\n" + line + "\n"
		}},
		{name: "E17 2 MiB", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"version":"`+liveProbeTestVersion+`"`, `"version":"`+liveProbeTestVersion+`","padding":"`+strings.Repeat("x", 2<<20)+`"`)
		}},
		{name: "finder E41 empty stdout", stdout: func(t *testing.T) string {
			t.Helper()
			return ""
		}},
		{name: "finder E41 a byte order mark", stdout: func(t *testing.T) string {
			t.Helper()
			return "\ufeff" + liveProbeReportWith(t, `"version"`, `"version"`)
		}},
		{name: "finder E41 a blank first line", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n" + liveProbeReportWith(t, `"version"`, `"version"`)
		}},
		{name: "finder E41 garbage after the line", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"version"`, `"version"`) + "\nDone.\n"
		}},
		{name: "a second JSON value on the same line", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"version"`, `"version"`) + " {}\n"
		}},
		{name: "not JSON", stdout: func(t *testing.T) string {
			t.Helper()
			return "hello\n"
		}},
		{name: "finder E43 schema_version 2", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"schema_version":1`, `"schema_version":2`)
		}},
		{name: "finder E43 another run id", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, liveProbeTestRunID, "run-20261128T090000-ffffff")
		}},
		{name: "upper-case spec_hash", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, liveProbeTestSpecHash, strings.ToUpper(liveProbeTestSpecHash))
		}},
		{name: "short spec_hash", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, liveProbeTestSpecHash, "9f2c")
		}},
		{name: "bad version", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, liveProbeTestVersion, "v1.2.0")
		}},
		{name: "bad node id", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"node_id":"next_post"`, `"node_id":"Next_post"`)
		}},
		{name: "bad connector", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"connector":"google-sheets"`, `"connector":"-sheets"`)
		}},
		{name: "connector with a newline", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"connector":"google-sheets"`, `"connector":"google\nsheets"`)
		}},
		{name: "empty operation", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"operation":"read_rows"`, `"operation":""`)
		}},
		{name: "unknown node status", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"status":"ok"`, `"status":"fine"`)
		}},
		{name: "unknown report status", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"status":"passed"`, `"status":"great"`)
		}},
		{name: "finder E42 negative latency", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"latency_ms":412`, `"latency_ms":-1`)
		}},
		{name: "fractional latency", stdout: func(t *testing.T) string {
			t.Helper()
			return liveProbeReportWith(t, `"latency_ms":412`, `"latency_ms":4.5`)
		}},
		{name: "finder E42 an ok node with an error code", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"status":"ok"`, `"status":"ok","error_code":"timeout"`)
		}},
		{name: "finder E42 a failed node without an error code", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "", 0))
		}},
		{name: "a bad error code", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "Bad Code", 0))
		}},
		{name: "finder E42 http_status 99", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "connector_error", 99))
		}},
		{name: "http_status 600", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "connector_error", 600))
		}},
		{name: "finder E42 nodes null", stdout: func(t *testing.T) string {
			t.Helper()

			return strings.Replace(liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusNoReadNodes), `"nodes":[]`, `"nodes":null`, 1)
		}},
		{name: "finder E43 a node id twice", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeOKNode("next_post", "google-sheets", "read_rows"), liveProbeOKNode("next_post", "google-sheets", "read_rows"))
		}},
		{name: "an unrequested node id", requested: []string{"next_post"}, stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeOKNode("next_post", "google-sheets", "read_rows"), liveProbeOKNode("fetch_mentions", "x", "list_mentions"))
		}},
		{name: "E17 passed with an error node", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "connector_error", 500))
		}},
		{name: "incomplete with only ok nodes", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusIncomplete, liveProbeOKNode("next_post", "google-sheets", "read_rows"))
		}},
	}
	for _, refusedCase := range refusedCases {
		t.Run("decode refuses "+refusedCase.name, func(t *testing.T) {
			stdout := refusedCase.stdout(t)

			_, err := deploy.DecodeLiveProbeReport([]byte(stdout), liveProbeTestRunID, refusedCase.requested)

			if err == nil {
				t.Errorf("expected the report refused, got no error for %.200q", stdout)
			}
		})
	}

	t.Run("through ProbeLive", liveProbeCheckReportsThroughProbeLive)
}

// liveProbeCheckReportsThroughProbeLive is T16's ProbeLive half (R16, R32; spec E17, E18; finder E33, E41–E45): every
// refused report is ErrLiveProbeRunFailed (exit 9) with reason bad_exit, bad_report or inconsistent_report, no record
// is saved, and the detail is the last redacted `forge probe: ` stderr line only.
func liveProbeCheckReportsThroughProbeLive(t *testing.T) {
	t.Helper()

	passedLine := func(t *testing.T) string {
		t.Helper()

		return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeOKNode("next_post", "google-sheets", "read_rows"))
	}
	failedLine := func(t *testing.T) string {
		t.Helper()

		return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusFailed, liveProbeFailedNode("next_post", deploymodels.LiveProbeNodeAuthFailed, "unauthorized", 401))
	}
	testCases := []struct {
		name       string
		stdout     func(t *testing.T) string
		exitCode   int
		stderr     string
		nodeIDs    []string
		wantReason string
		wantDetail string // "" = the detail must be empty
		notDetail  []string
	}{
		{name: "E17 an extra field", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, `"schema_version":1`, `"schema_version":1,"extra":1`)
		}, wantReason: "bad_report"},
		{name: "E17 two JSON lines", stdout: func(t *testing.T) string {
			t.Helper()
			return passedLine(t) + "\n" + passedLine(t)
		}, wantReason: "bad_report"},
		{name: "E17 2 MiB", stdout: func(t *testing.T) string {
			t.Helper()
			return strings.Repeat(" ", 2<<20) + passedLine(t)
		}, wantReason: "bad_report"},
		{name: "finder E41 empty stdout", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n"
		}, wantReason: "bad_report"},
		{name: "a second JSON value on the same line", stdout: func(t *testing.T) string {
			t.Helper()
			return passedLine(t) + " {}\n"
		}, wantReason: "bad_report"},
		{name: "E17 exit 3", stdout: passedLine, exitCode: 3, wantReason: "bad_exit"},
		{name: "E17 exit 0 with status failed", stdout: failedLine, exitCode: 0, wantReason: "inconsistent_report"},
		{name: "exit 1 with status passed", stdout: passedLine, exitCode: 1, wantReason: "inconsistent_report"},
		{name: "E17 passed with an error node", exitCode: 0, wantReason: "inconsistent_report", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeFailedNode("next_post", deploymodels.LiveProbeNodeError, "connector_error", 500))
		}},
		{name: "finder E43 another run id", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportWith(t, liveProbeTestRunID, "run-20261128T090000-ffffff")
		}, wantReason: "bad_report"},
		{name: "an unrequested node", nodeIDs: []string{"next_post"}, wantReason: "bad_report", stdout: func(t *testing.T) string {
			t.Helper()

			return liveProbeReportOfNodes(t, deploymodels.LiveProbeStatusPassed, liveProbeOKNode("next_post", "google-sheets", "read_rows"), liveProbeOKNode("record", "google-sheets", "update_row"))
		}},
		{name: "finder E33 E44 a usage error (exit 2) shows its forge probe line", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n"
		}, exitCode: 2,
			stderr: "(node:123) ExperimentalWarning: type stripping\nforge probe: unknown node \"fetch_mentions\"\n", wantReason: "bad_exit", wantDetail: `unknown node "fetch_mentions"`},
		{name: "E18 a key in the forge probe line is redacted", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n"
		}, exitCode: 1,
			stderr: "forge probe: unexpected " + liveProbeReportFakeKey + "\n", wantReason: "bad_report", wantDetail: "[REDACTED]", notDetail: []string{liveProbeReportFakeKey}},
		{name: "E18 an MCP server's last line never reaches the detail", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n"
		}, exitCode: 1,
			stderr: "{\"email\":\"jane@example.com\"}\n", wantReason: "bad_report", notDetail: []string{"jane@example.com"}},
		{name: "E18 the last forge probe line wins over later server output", stdout: func(t *testing.T) string {
			t.Helper()
			return "\n"
		}, exitCode: 2,
			stderr: "forge probe: first\nforge probe: missing value for --node\n{\"email\":\"jane@example.com\"}\n", wantReason: "bad_exit", wantDetail: "missing value for --node", notDetail: []string{"jane@example.com", "first"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			fixture.replaceSpec(t, liveProbeSpecWithMentions(t))
			fixture.runner.stdout = testCase.stdout(t)
			fixture.runner.exitCode = testCase.exitCode
			fixture.runner.stderr = testCase.stderr

			record, err := fixture.probeLive(t, testCase.nodeIDs...)

			var runError *deployerrors.ErrLiveProbeRunFailed
			if !errors.As(err, &runError) || runError.Reason != testCase.wantReason {
				t.Fatalf("expected ErrLiveProbeRunFailed %s, got %v", testCase.wantReason, err)
			}
			liveProbeRequireExit(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if runError.ErrorCode() != "live_probe_run_failed" {
				t.Errorf("expected live_probe_run_failed, got %s", runError.ErrorCode())
			}
			if testCase.wantDetail == "" && runError.Detail != "" {
				t.Errorf("expected an empty detail, got %q", runError.Detail)
			}
			if testCase.wantDetail != "" && !strings.Contains(runError.Detail, testCase.wantDetail) {
				t.Errorf("expected the detail to hold %q, got %q", testCase.wantDetail, runError.Detail)
			}
			for _, unwanted := range testCase.notDetail {
				if strings.Contains(runError.Detail, unwanted) || strings.Contains(err.Error(), unwanted) || strings.Contains(fixture.logBuffer.String(), unwanted) {
					t.Errorf("%q must reach no detail, error or log", unwanted)
				}
			}
			if record != nil || len(fixture.savedProbeFiles(t)) != 0 {
				t.Errorf("expected no record, got %+v and %v", record, fixture.savedProbeFiles(t))
			}
		})
	}

	t.Run("finder E45 a long unicode forge probe line is cut to 200 characters on a rune boundary", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		fixture.runner.stdout = "\n"
		fixture.runner.exitCode = 1
		fixture.runner.stderr = "forge probe: unexpected " + strings.Repeat("é✓", 200) + "\n"

		_, err := fixture.probeLive(t)

		var runError *deployerrors.ErrLiveProbeRunFailed
		if !errors.As(err, &runError) {
			t.Fatalf("expected ErrLiveProbeRunFailed, got %v", err)
		}
		if !utf8.ValidString(runError.Detail) || utf8.RuneCountInString(runError.Detail) > 200 || runError.Detail == "" {
			t.Errorf("expected valid UTF-8 of at most 200 characters, got %d characters %q", utf8.RuneCountInString(runError.Detail), runError.Detail)
		}
	})

	t.Run("finder E44 exit 1 with a valid failed report is accepted", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		fixture.runner.stdout = failedLine(t) + "\n"
		fixture.runner.exitCode = 1

		record, err := fixture.probeLive(t)

		var failedError *deployerrors.ErrLiveProbeFailed
		if !errors.As(err, &failedError) || record == nil {
			t.Errorf("expected the record and ErrLiveProbeFailed, got %+v and %v", record, err)
		}
	})
}
