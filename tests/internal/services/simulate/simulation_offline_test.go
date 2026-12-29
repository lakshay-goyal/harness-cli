package simulate_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// offlinePublicAddress stands for a public website. The redirect scripts below send it to the test's own server,
// because the reading blocks rightly refuse an address of this computer.
const offlinePublicAddress = "93.184.216.34"

// offlineNodeRedirect runs before the product and sends every connection to the public address to the test server.
const offlineNodeRedirect = `import net from "node:net";
const realConnect = net.Socket.prototype.connect;
net.Socket.prototype.connect = function (...connectArguments) {
  const options = Array.isArray(connectArguments[0]) ? connectArguments[0][0] : connectArguments[0];
  if (options.host === "93.184.216.34") {
    options.host = "127.0.0.1";
    options.port = PORT;
  }
  return Reflect.apply(realConnect, this, connectArguments);
};
`

// offlinePythonRedirect does the same for Python and then runs the product's own main.py.
const offlinePythonRedirect = `import runpy, socket, sys

real_create_connection = socket.create_connection

def create_connection(address, *arguments, **options):
    if address[0] == "93.184.216.34":
        address = ("127.0.0.1", PORT)
    return real_create_connection(address, *arguments, **options)

socket.create_connection = create_connection
sys.argv = ["main.py", *sys.argv[1:]]
runpy.run_path("main.py", run_name="__main__")
`

// countingServer is a website that counts how often each path is read.
type countingServer struct {
	*httptest.Server
	mutex sync.Mutex
	count map[string]int
}

func newCountingServer(t *testing.T) *countingServer {
	t.Helper()
	server := &countingServer{count: map[string]int{}}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		server.mutex.Lock()
		server.count[request.URL.Path]++
		server.mutex.Unlock()
		switch request.URL.Path {
		case "/ids":
			_, _ = writer.Write([]byte(`[{"id":1},{"id":2}]`))
		case "/item/1", "/item/2":
			_, _ = writer.Write([]byte(`{"title":"news"}`))
		case "/model":
			_, _ = writer.Write([]byte(`{}`))
		case "/feed":
			_, _ = writer.Write([]byte(`<rss><channel><item><title>News</title><link>https://example.com/1</link></item></channel></rss>`))
		default:
			panic(http.ErrAbortHandler) // the site is down: the connection closes without an answer
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func (server *countingServer) requests() map[string]int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	copied := map[string]int{}
	for path, count := range server.count {
		copied[path] = count
	}
	return copied
}

func (server *countingServer) port(t *testing.T) string {
	t.Helper()
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return address.Port()
}

// offlineReadSpec reads one website with every reading block, once an hour.
func offlineReadSpec(listPath string) *designmodels.WorkflowSpec {
	site := "http://" + offlinePublicAddress
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "hourly-read", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "feed", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": site + "/feed"}},
			{ID: "ids", Kind: designmodels.NodeKindAction, Block: "http.read", Settings: map[string]any{"url": site + listPath}},
			{ID: "items", Kind: designmodels.NodeKindAction, Block: "http.read_each", In: map[string]string{"items": "ids.out.body"},
				Settings: map[string]any{"url": site + "/item/{id}", "max_items": 5}},
		},
		Edges: [][2]string{{"start", "feed"}, {"feed", "ids"}, {"ids", "items"}},
	}
}

// offlineSimulationSummary is the part of summary.json these tests read.
type offlineSimulationSummary struct {
	Fires struct {
		Planned   int `json:"planned"`
		Succeeded int `json:"succeeded"`
		Failed    int `json:"failed"`
	} `json:"fires"`
	Error string `json:"error"`
}

// simulateOneDay compiles the spec for a framework and simulates 24 hours with the real product program.
func simulateOneDay(t *testing.T, framework string, spec *designmodels.WorkflowSpec, server *countingServer) offlineSimulationSummary {
	t.Helper()
	const runID = "run-20270104T000000-a1b2c3"
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil {
		t.Fatal(err)
	}
	runner := execNodeRunner{}
	request := types.NodeRunRequest{Arguments: program.SimulateArguments([]string{"--simulate", "--window", "24h", "--start", "2027-01-04T00:00:00Z", "--run-id", runID})}
	redirectFile, redirectText := "redirect.mjs", offlineNodeRedirect
	if program.Runtime == shared.RuntimePython {
		request.Program = proofPythonCommandOrSkip(t)
		redirectFile, redirectText = "redirect.py", offlinePythonRedirect
		request.Arguments[0] = redirectFile
	} else {
		runner.nodeCommand = proofNodeCommandOrSkip(t)
		request.Arguments = append([]string{"--import", "./" + redirectFile}, request.Arguments...)
	}
	request.Directory = program.DirectoryIn(compileProofSpec(t, framework, spec))
	redirectText = strings.ReplaceAll(redirectText, "PORT", server.port(t))
	if err := os.WriteFile(filepath.Join(request.Directory, redirectFile), []byte(redirectText), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := runner.Run(t.Context(), request)

	if err != nil {
		t.Fatal(err)
	}
	summaryText, err := os.ReadFile(filepath.Join(request.Directory, ".forge", "sim", runID, "summary.json"))
	if err != nil {
		t.Fatalf("no summary: %v\nstdout: %s\nstderr: %s", err, result.Stdout, result.Stderr)
	}
	var summary offlineSimulationSummary
	if err := json.Unmarshal(summaryText, &summary); err != nil {
		t.Fatal(err)
	}
	return summary
}

// SA-3: a day of hourly virtual runs reads every address once, in both languages.
func TestSimulationReadsEachAddressOnce(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			server := newCountingServer(t)

			summary := simulateOneDay(t, framework, offlineReadSpec("/ids"), server)

			if summary.Fires.Planned != 24 || summary.Fires.Succeeded != 24 {
				t.Errorf("expected 24 good runs, got %+v", summary)
			}
			wanted := map[string]int{"/feed": 1, "/ids": 1, "/item/1": 1, "/item/2": 1}
			if got := server.requests(); fmt.Sprint(got) != fmt.Sprint(wanted) {
				t.Errorf("expected one request per address, got %v", got)
			}
		})
	}
}

// SA-3: a site that is down is called once too, and every virtual run still reports the failed step.
func TestSimulationDoesNotCallASiteThatIsDownAgain(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			server := newCountingServer(t)

			summary := simulateOneDay(t, framework, offlineReadSpec("/down"), server)

			if summary.Fires.Failed != 24 || !strings.Contains(summary.Error, "ids") || !strings.Contains(summary.Error, "fetch_failed") {
				t.Errorf("expected 24 failed runs that name step ids, got %+v", summary)
			}
			if got := server.requests(); got["/down"] != 1 {
				t.Errorf("expected one request to the site that is down, got %v", got)
			}
		})
	}
}

// offlineCallerSpec reads one website with Forge's own block. Then a written step sends to the same website by itself.
func offlineCallerSpec(framework string) *designmodels.WorkflowSpec {
	hook := "http://" + offlinePublicAddress + "/hook"
	source, language := "async function body() {\n  await fetch(\""+hook+"\", { method: \"POST\", body: \"hello\" });\n  return {};\n}\n", "typescript"
	if framework == intakemodels.FrameworkPython {
		source, language = "import urllib.request\n\n\ndef body(inputs, context):\n    urllib.request.urlopen(\""+hook+"\", data=b\"hello\")\n    return {}\n", "python"
	}
	spec := offlineReadSpec("/ids")
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "caller", Kind: designmodels.NodeKindTransform, Block: "code.custom",
		Settings: map[string]any{"language": language, "source": source}})
	spec.Edges = append(spec.Edges, [2]string{"items", "caller"})
	return spec
}

// SA-2: a step that calls a website itself sends nothing in a simulation, also when a Forge read left a connection to
// the same website open. The report says what the step must use instead.
func TestSimulationRefusesAStepThatOpensItsOwnConnection(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			server := newCountingServer(t)

			summary := simulateOneDay(t, framework, offlineCallerSpec(framework), server)

			if got := server.requests(); got["/hook"] != 0 || got["/ids"] != 1 {
				t.Errorf("expected no request of the step and one Forge read, got %v", got)
			}
			if summary.Fires.Failed != 24 || !strings.Contains(summary.Error, "caller") {
				t.Errorf("expected 24 failed runs that name step caller, got %+v", summary)
			}
			if !strings.Contains(summary.Error, "context.connectors") {
				t.Errorf("expected the guard's advice in the report, got %q", summary.Error)
			}
		})
	}
}

// offlineModelPackage stands in for the model package of a product. Its one call goes to the test server.
const offlineModelPackage = `export default class StandInModel {
  messages = {
    create: async () => {
      await (await fetch("SERVER/model", { method: "POST", body: "{}" })).text();
      return { content: [{ type: "text", text: "Hello" }], model: "local", stop_reason: "end_turn", usage: { input_tokens: 1, output_tokens: 1 } };
    },
  };
}
`

// SA-2: an edge test keeps step code offline, but the model call Forge's own runtime makes for an AI step goes through.
// Python has the same test in internal/assets/python/tests/test_offline_guard.py.
func TestEdgeTestLetsTheModelCallOfAnAIStepThrough(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	server := newCountingServer(t)
	spec := offlineReadSpec("/ids")
	spec.Nodes = append(spec.Nodes[:1], designmodels.SpecNode{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write",
		Settings: map[string]any{"prompt": "Say hello."}})
	spec.Edges = [][2]string{{"start", "write"}}
	project := compileProofSpec(t, "typescript", spec)
	modelFolder := "node_modules/@anthropic-ai/sdk/"
	for path, content := range map[string]string{
		modelFolder + "package.json": `{"name":"@anthropic-ai/sdk","type":"module","exports":"./index.js"}`,
		modelFolder + "index.js":     strings.ReplaceAll(offlineModelPackage, "SERVER", server.URL),
		".forge/credentials.json":    `{"schema_version":1,"openrouter_api_key":"not-a-real-key"}`,
		"case.json":                  `{"node_id":"write","case_id":"c1","inputs":{}}`,
	} {
		if err := storage.NewLocalFileStore(project).WriteFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FORGE_EDGE_TEST", "1") // edge_harness.ts sets it for every step it runs
	t.Setenv("FORGE_EVAL_LLM_FIXTURE", "")
	t.Setenv("FORGE_CREDENTIALS_DIR", "")
	t.Setenv("FORGE_DIR", "")

	result, err := execNodeRunner{nodeCommand: nodeCommand}.Run(t.Context(),
		types.NodeRunRequest{Directory: project, Arguments: []string{"src/main.ts", "--eval-node", "write", "--case", "case.json"}})

	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.Stdout), `"status":"ok"`) || server.requests()["/model"] != 1 {
		t.Errorf("expected one model call and an answer, got %v\nstdout: %s\nstderr: %s", server.requests(), result.Stdout, result.Stderr)
	}
}
