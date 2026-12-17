package toolrunner

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"artex.local/artex/internal/toolrunnerapi"
)

func testRunner(t *testing.T, outputLimit int) *Server {
	t.Helper()
	runner, err := New(Config{
		Workspace:      t.TempDir(),
		MaxConcurrency: 1,
		MaxOutputBytes: outputLimit,
		Catalog: map[string]toolrunnerapi.Tool{
			"echo":       {Name: "echo", Binary: "echo", Description: "fixture"},
			"env":        {Name: "env", Binary: "env", Description: "fixture"},
			"sleep":      {Name: "sleep", Binary: "sleep", Description: "fixture"},
			"ffuf":       {Name: "ffuf", Binary: "echo", Description: "fixture"},
			"awk":        {Name: "awk", Binary: "echo", Description: "fixture"},
			"bbot":       {Name: "bbot", Binary: "echo", Description: "fixture"},
			"find":       {Name: "find", Binary: "echo", Description: "fixture"},
			"socat":      {Name: "socat", Binary: "echo", Description: "fixture"},
			"nuclei":     {Name: "nuclei", Binary: "echo", Description: "fixture"},
			"kiterunner": {Name: "kiterunner", Binary: "echo", Description: "fixture"},
			"jwt-tool":   {Name: "jwt-tool", Binary: "echo", Description: "fixture"},
			"mysql":      {Name: "mysql", Binary: "echo", Description: "fixture"},
			"psql":       {Name: "psql", Binary: "echo", Description: "fixture"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestRunnerInjectsOnlyValidatedProxyEnvironment(t *testing.T) {
	runner := testRunner(t, 16<<10)
	handler := runner.Handler()
	job := startFixture(t, handler, toolrunnerapi.StartRequest{
		Tool: "env", ProxyURL: "http://capture.internal:8788",
	})
	job = waitFixture(t, handler, job.ID)
	if job.Status != "succeeded" {
		t.Fatalf("proxy env job failed: %+v", job)
	}
	for _, want := range []string{
		"HTTP_PROXY=http://capture.internal:8788",
		"HTTPS_PROXY=http://capture.internal:8788",
		"ALL_PROXY=http://capture.internal:8788",
		"NODE_USE_ENV_PROXY=1",
		"PIP_TARGET=" + runner.cfg.Workspace + "/python-packages",
		"PYTHONPATH=" + runner.cfg.Workspace + "/python-packages:/opt/security-tools/python",
		"PIP_NO_CACHE_DIR=1",
	} {
		if !strings.Contains(job.Output, want) {
			t.Fatalf("runner environment is missing %q: %s", want, job.Output)
		}
	}

	for _, req := range []toolrunnerapi.StartRequest{
		{Tool: "env", ProxyURL: "ftp://capture.internal:21"},
		{Tool: "env", ProxyCAPEM: "not-a-certificate"},
		{Tool: "env", ProxyURL: "http://capture.internal:8788", ProxyCAPEM: "not-a-certificate"},
	} {
		status, body := doJSON(t, handler, http.MethodPost, "/v1/jobs", req)
		if status != http.StatusBadRequest {
			t.Fatalf("invalid proxy config accepted: status=%d body=%s", status, body)
		}
	}
}

func TestYsoSerialArgumentsRequireSafeFileOutput(t *testing.T) {
	valid := []toolrunnerapi.StartRequest{
		{Tool: "ysoserial", Args: []string{"--list"}},
		{Tool: "ysoserial", Args: []string{"--output", "payload.bin", "URLDNS", "http://127.0.0.1/qa"}},
		{Tool: "ysoserial", WorkingDirectory: "/shared/job", Args: []string{"--output", "/shared/job/payload.bin", "CommonsCollections6", "id"}},
	}
	for _, req := range valid {
		if err := validateRequest(req); err != nil {
			t.Fatalf("validateRequest(%#v) returned %v", req.Args, err)
		}
	}

	invalid := []toolrunnerapi.StartRequest{
		{Tool: "ysoserial", Args: []string{"URLDNS", "http://127.0.0.1/qa"}},
		{Tool: "ysoserial", Args: []string{"--output", "../payload.bin", "URLDNS", "http://127.0.0.1/qa"}},
		{Tool: "ysoserial", Args: []string{"--output", "/workspace/payload.bin", "URLDNS", "http://127.0.0.1/qa"}},
		{Tool: "ysoserial", WorkingDirectory: "/shared/job", Args: []string{"--output", "/shared/other/payload.bin", "URLDNS", "http://127.0.0.1/qa"}},
	}
	for _, req := range invalid {
		if err := validateRequest(req); err == nil {
			t.Fatalf("validateRequest(%#v) unexpectedly succeeded", req.Args)
		}
	}
}

func doJSON(t *testing.T, handler http.Handler, method, path string, payload any) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &body)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func startFixture(t *testing.T, handler http.Handler, req toolrunnerapi.StartRequest) toolrunnerapi.Job {
	t.Helper()
	status, body := doJSON(t, handler, http.MethodPost, "/v1/jobs", req)
	if status != http.StatusAccepted {
		t.Fatalf("start status=%d body=%s", status, body)
	}
	var job toolrunnerapi.Job
	if err := json.Unmarshal(body, &job); err != nil {
		t.Fatal(err)
	}
	return job
}

func waitFixture(t *testing.T, handler http.Handler, id string) toolrunnerapi.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status, body := doJSON(t, handler, http.MethodGet, "/v1/jobs/"+id+"/output", nil)
		if status != http.StatusOK {
			t.Fatalf("get status=%d body=%s", status, body)
		}
		var job toolrunnerapi.Job
		if err := json.Unmarshal(body, &job); err != nil {
			t.Fatal(err)
		}
		if toolrunnerapi.Terminal(job.Status) {
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job did not finish")
	return toolrunnerapi.Job{}
}

func TestRunnerExecutesArgvWithoutShellInterpretation(t *testing.T) {
	runner := testRunner(t, 1024)
	job := startFixture(t, runner.Handler(), toolrunnerapi.StartRequest{Tool: "echo", Args: []string{"literal;uname", "$(id)", "|", "whoami"}})
	job = waitFixture(t, runner.Handler(), job.ID)
	if job.Status != "succeeded" || strings.TrimSpace(job.Output) != "literal;uname $(id) | whoami" {
		t.Fatalf("unexpected job: %+v", job)
	}
}

func TestRunnerRejectsUnknownToolAndShellEscapeOption(t *testing.T) {
	runner := testRunner(t, 1024)
	if status, _ := doJSON(t, runner.Handler(), http.MethodPost, "/v1/jobs", toolrunnerapi.StartRequest{Tool: "bash"}); status != http.StatusBadRequest {
		t.Fatalf("unknown tool status=%d", status)
	}
	status, body := doJSON(t, runner.Handler(), http.MethodPost, "/v1/jobs", toolrunnerapi.StartRequest{Tool: "ffuf", Args: []string{"-input-cmd", "id"}})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "disabled") {
		t.Fatalf("ffuf escape status=%d body=%s", status, body)
	}
	cases := []toolrunnerapi.StartRequest{
		{Tool: "awk", Args: []string{`BEGIN { system("id") }`}},
		{Tool: "find", Args: []string{".", "-exec", "id", ";"}},
		{Tool: "socat", Args: []string{"TCP-LISTEN:1", "EXEC:id"}},
		{Tool: "nuclei", Args: []string{"-t", "https://untrusted.invalid/template.yaml"}},
		{Tool: "bbot", Args: []string{"--install-all-deps"}},
		{Tool: "bbot", Args: []string{"--force-deps"}},
		{Tool: "kiterunner", Args: []string{"scan", "https://target.invalid", "-A", "apiroutes-240228"}},
		{Tool: "jwt-tool", Args: []string{"-t", "https://target.invalid", "-np"}},
		{Tool: "psql", Args: []string{"-c", "COPY evidence TO PROGRAM 'id'"}},
		{Tool: "psql", Stdin: `\! id`},
		{Tool: "mysql", Args: []string{"--execute", "system id"}},
	}
	for _, request := range cases {
		status, body = doJSON(t, runner.Handler(), http.MethodPost, "/v1/jobs", request)
		if status != http.StatusBadRequest {
			t.Fatalf("escape accepted for %s: status=%d body=%s", request.Tool, status, body)
		}
	}
}

func TestNucleiBundledTemplateSelection(t *testing.T) {
	if !needsBundledNucleiTemplates([]string{"-u", "http://target"}) {
		t.Fatal("ordinary scan did not select bundled templates")
	}
	if needsBundledNucleiTemplates([]string{"-version"}) {
		t.Fatal("version request should not select templates")
	}
	if needsBundledNucleiTemplates([]string{"-t", "/opt/security-tools/nuclei-templates/http"}) {
		t.Fatal("explicit bundled templates should not be duplicated")
	}
}

func TestBBOTPinnedDependencySelection(t *testing.T) {
	if !needsBBOTNoDeps([]string{"-t", "example.invalid", "-p", "passive"}) {
		t.Fatal("ordinary BBOT scan did not enforce --no-deps")
	}
	if needsBBOTNoDeps([]string{"--version"}) {
		t.Fatal("version request should not add scan flags")
	}
	if needsBBOTNoDeps([]string{"-t", "example.invalid", "--no-deps"}) {
		t.Fatal("explicit --no-deps should not be duplicated")
	}
}

func TestKiterunnerReplacesHiddenForwardedForDefault(t *testing.T) {
	if !needsKiterunnerSafeHeader([]string{"brute", "https://target.invalid", "-w", "/opt/security-tools/wordlists/api.txt"}) {
		t.Fatal("ordinary Kiterunner scan did not select the safe explicit header")
	}
	if needsKiterunnerSafeHeader([]string{"brute", "https://target.invalid", "-H", "Authorization: Bearer token"}) {
		t.Fatal("an explicit header should already replace Kiterunner's default")
	}
	if needsKiterunnerSafeHeader([]string{"version"}) {
		t.Fatal("version request should not add scan flags")
	}
}

func TestRunnerTimeoutCancelAndOutputLimit(t *testing.T) {
	runner := testRunner(t, 4)
	handler := runner.Handler()

	limited := startFixture(t, handler, toolrunnerapi.StartRequest{Tool: "echo", Args: []string{"0123456789"}})
	limited = waitFixture(t, handler, limited.ID)
	if limited.Output != "0123" || !limited.OutputLimited || limited.OutputBytes < 10 {
		t.Fatalf("output limit not enforced: %+v", limited)
	}

	timed := startFixture(t, handler, toolrunnerapi.StartRequest{Tool: "sleep", Args: []string{"5"}, TimeoutSeconds: 1})
	timed = waitFixture(t, handler, timed.ID)
	if timed.Status != "timed_out" {
		t.Fatalf("expected timeout, got %+v", timed)
	}

	canceled := startFixture(t, handler, toolrunnerapi.StartRequest{Tool: "sleep", Args: []string{"5"}})
	status, body := doJSON(t, handler, http.MethodDelete, "/v1/jobs/"+canceled.ID, nil)
	if status != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", status, body)
	}
	canceled = waitFixture(t, handler, canceled.ID)
	if canceled.Status != "canceled" {
		t.Fatalf("expected canceled, got %+v", canceled)
	}
}

func TestRunnerBoundsActiveQueue(t *testing.T) {
	runner, err := New(Config{
		Workspace:      t.TempDir(),
		MaxConcurrency: 1,
		MaxJobs:        2,
		MaxOutputBytes: 1024,
		Catalog: map[string]toolrunnerapi.Tool{
			"sleep": {Name: "sleep", Binary: "sleep", Description: "fixture"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := runner.Handler()
	first := startFixture(t, handler, toolrunnerapi.StartRequest{Tool: "sleep", Args: []string{"5"}})
	second := startFixture(t, handler, toolrunnerapi.StartRequest{Tool: "sleep", Args: []string{"5"}})
	status, body := doJSON(t, handler, http.MethodPost, "/v1/jobs", toolrunnerapi.StartRequest{Tool: "sleep", Args: []string{"1"}})
	if status != http.StatusTooManyRequests || !strings.Contains(string(body), "queue is full") {
		t.Fatalf("full queue status=%d body=%s", status, body)
	}
	for _, id := range []string{first.ID, second.ID} {
		_, _ = doJSON(t, handler, http.MethodDelete, "/v1/jobs/"+id, nil)
		job := waitFixture(t, handler, id)
		if job.Status != "canceled" {
			t.Fatalf("expected canceled queue job, got %+v", job)
		}
	}
}
