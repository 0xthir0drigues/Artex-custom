package toolrunner

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"artex.local/artex/internal/toolrunnerapi"
)

const (
	defaultTimeout = 5 * time.Minute
	maxTimeout     = 30 * time.Minute
	maxArgs        = 256
	maxArgBytes    = 64 << 10
	maxProxyCAPEM  = 64 << 10
)

type Config struct {
	Workspace       string
	SharedWorkspace string
	MaxConcurrency  int
	MaxJobs         int
	MaxOutputBytes  int
	Catalog         map[string]toolrunnerapi.Tool
}

type Server struct {
	cfg  Config
	sem  chan struct{}
	mu   sync.RWMutex
	jobs map[string]*job
}

type job struct {
	mu         sync.RWMutex
	info       toolrunnerapi.Job
	stdin      string
	workDir    string
	proxyURL   string
	proxyCAPEM string
	output     limitedBuffer
	cancel     context.CancelFunc
	cancelKind string
}

type limitedBuffer struct {
	mu      sync.Mutex
	buf     strings.Builder
	max     int
	total   int
	limited bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += len(p)
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		if remaining > len(p) {
			remaining = len(p)
		}
		_, _ = b.buf.Write(p[:remaining])
	}
	if b.total > b.max {
		b.limited = true
	}
	return len(p), nil
}

func (b *limitedBuffer) snapshot() (string, int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String(), b.total, b.limited
}

func New(cfg Config) (*Server, error) {
	if cfg.Workspace == "" {
		cfg.Workspace = "/workspace"
	}
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 4
	}
	if cfg.MaxJobs <= 0 {
		cfg.MaxJobs = 64
	}
	if cfg.MaxOutputBytes <= 0 {
		cfg.MaxOutputBytes = 8 << 20
	}
	if cfg.Catalog == nil {
		cfg.Catalog = toolrunnerapi.Catalog
	}
	if err := os.MkdirAll(filepath.Join(cfg.Workspace, "jobs"), 0o700); err != nil {
		return nil, fmt.Errorf("create runner workspace: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.Workspace, "python-packages"), 0o700); err != nil {
		return nil, fmt.Errorf("create runner Python package directory: %w", err)
	}
	if cfg.SharedWorkspace != "" {
		cfg.SharedWorkspace = filepath.Clean(cfg.SharedWorkspace)
		if !filepath.IsAbs(cfg.SharedWorkspace) {
			return nil, fmt.Errorf("shared runner workspace must be absolute")
		}
		if err := os.MkdirAll(cfg.SharedWorkspace, 0o700); err != nil {
			return nil, fmt.Errorf("create shared runner workspace: %w", err)
		}
	}
	return &Server{cfg: cfg, sem: make(chan struct{}, cfg.MaxConcurrency), jobs: map[string]*job{}}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /v1/tools", s.tools)
	mux.HandleFunc("POST /v1/jobs", s.start)
	mux.HandleFunc("GET /v1/jobs/{id}", s.get)
	mux.HandleFunc("GET /v1/jobs/{id}/output", s.output)
	mux.HandleFunc("DELETE /v1/jobs/{id}", s.stop)
	return http.MaxBytesHandler(mux, 2<<20)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "tools": len(s.cfg.Catalog)})
}

func (s *Server) tools(w http.ResponseWriter, _ *http.Request) {
	tools := make([]toolrunnerapi.Tool, 0, len(s.cfg.Catalog))
	for _, tool := range s.cfg.Catalog {
		if _, err := exec.LookPath(tool.Binary); err == nil {
			tools = append(tools, tool)
		}
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var req toolrunnerapi.StartRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	tool, ok := s.cfg.Catalog[req.Tool]
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tool %q is not allowed", req.Tool))
		return
	}
	if _, err := exec.LookPath(tool.Binary); err != nil {
		writeError(w, http.StatusServiceUnavailable, fmt.Errorf("tool %q is not installed", req.Tool))
		return
	}
	if err := validateRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := validateWorkingDirectory(req.WorkingDirectory, s.cfg.SharedWorkspace); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id, err := randomID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().UTC()
	j := &job{
		info:       toolrunnerapi.Job{ID: id, Tool: req.Tool, Args: append([]string(nil), req.Args...), Status: "queued", CreatedAt: now.Format(time.RFC3339Nano)},
		stdin:      req.Stdin,
		workDir:    req.WorkingDirectory,
		proxyURL:   req.ProxyURL,
		proxyCAPEM: req.ProxyCAPEM,
		output:     limitedBuffer{max: s.cfg.MaxOutputBytes},
	}
	s.mu.Lock()
	for len(s.jobs) >= s.cfg.MaxJobs {
		oldestID := ""
		oldestCreated := ""
		for candidateID, candidate := range s.jobs {
			candidate.mu.RLock()
			terminal := toolrunnerapi.Terminal(candidate.info.Status)
			created := candidate.info.CreatedAt
			candidate.mu.RUnlock()
			if terminal && (oldestID == "" || created < oldestCreated) {
				oldestID, oldestCreated = candidateID, created
			}
		}
		if oldestID == "" {
			s.mu.Unlock()
			writeError(w, http.StatusTooManyRequests, fmt.Errorf("runner queue is full (%d jobs)", s.cfg.MaxJobs))
			return
		}
		delete(s.jobs, oldestID)
	}
	s.jobs[id] = j
	s.mu.Unlock()
	go s.execute(j, tool, req.TimeoutSeconds)
	writeJSON(w, http.StatusAccepted, j.snapshot(false))
}

func validateRequest(req toolrunnerapi.StartRequest) error {
	if len(req.Args) > maxArgs {
		return fmt.Errorf("at most %d arguments are allowed", maxArgs)
	}
	if len(req.Stdin) > toolrunnerapi.MaxStdinBytes {
		return fmt.Errorf("stdin exceeds %d bytes", toolrunnerapi.MaxStdinBytes)
	}
	if err := validateProxyConfig(req.ProxyURL, req.ProxyCAPEM); err != nil {
		return err
	}
	total := 0
	for _, arg := range req.Args {
		if strings.IndexByte(arg, 0) >= 0 {
			return errors.New("arguments must not contain NUL bytes")
		}
		total += len(arg)
	}
	if total > maxArgBytes {
		return fmt.Errorf("arguments exceed %d bytes", maxArgBytes)
	}
	// ffuf's input-cmd invokes a shell internally and would bypass the argv-only
	// boundary. Wordlists and stdin remain available without it.
	if req.Tool == "ffuf" {
		for _, arg := range req.Args {
			if arg == "-input-cmd" || arg == "--input-cmd" ||
				strings.HasPrefix(arg, "-input-cmd=") || strings.HasPrefix(arg, "--input-cmd=") {
				return errors.New("ffuf input-cmd is disabled because it executes a local shell")
			}
		}
	}
	if req.Tool == "awk" {
		for _, arg := range req.Args {
			lower := strings.ToLower(arg)
			if strings.Contains(lower, "system") || strings.Contains(arg, "|") ||
				strings.Contains(lower, "@include") || strings.Contains(lower, "@load") ||
				arg == "-f" || strings.HasPrefix(arg, "-f") ||
				arg == "--file" || strings.HasPrefix(arg, "--file=") ||
				arg == "-l" || strings.HasPrefix(arg, "-l") ||
				arg == "--load" || strings.HasPrefix(arg, "--load=") {
				return errors.New("awk program/file loading and process execution features are disabled; pass data through stdin")
			}
		}
	}
	if req.Tool == "find" {
		for _, arg := range req.Args {
			switch arg {
			case "-exec", "-execdir", "-ok", "-okdir", "-delete":
				return fmt.Errorf("find option %q is disabled in the runner", arg)
			}
		}
	}
	if req.Tool == "socat" {
		for _, arg := range req.Args {
			upper := strings.ToUpper(arg)
			if strings.Contains(upper, "EXEC:") || strings.Contains(upper, "SYSTEM:") || strings.Contains(upper, "SHELL:") {
				return errors.New("socat process-execution addresses are disabled")
			}
		}
	}
	if req.Tool == "nuclei" {
		const nucleiTemplateRoot = "/opt/security-tools/nuclei-templates"
		for i, arg := range req.Args {
			flag, val, hasEq := strings.Cut(arg, "=")
			switch flag {
			case "-t", "-templates", "--templates", "-w", "-workflows", "--workflows":
				if !hasEq {
					if i+1 >= len(req.Args) {
						return errors.New("nuclei accepts only the bundled signed template directory")
					}
					val = req.Args[i+1]
				}
				if !pathWithin(nucleiTemplateRoot, val) {
					return errors.New("nuclei accepts only the bundled signed template directory")
				}
			}
		}
	}
	if req.Tool == "bbot" {
		for _, arg := range req.Args {
			switch arg {
			case "--force-deps", "--retry-deps", "--install-all-deps":
				return fmt.Errorf("bbot dependency option %q is disabled; the runner uses only pinned image dependencies", arg)
			}
		}
	}
	if req.Tool == "kiterunner" {
		for _, arg := range req.Args {
			if arg == "-A" || arg == "--assetnote-wordlist" {
				return errors.New("Kiterunner runtime wordlist downloads are disabled; use /opt/security-tools/wordlists/api.txt")
			}
		}
	}
	if req.Tool == "jwt-tool" {
		for _, arg := range req.Args {
			if arg == "-np" || arg == "--noproxy" {
				return errors.New("jwt_tool proxy bypass is disabled; target requests must retain the runner capture policy")
			}
		}
	}
	if req.Tool == "ysoserial" {
		if len(req.Args) == 1 && req.Args[0] == "--list" {
			return nil
		}
		if len(req.Args) != 4 || req.Args[0] != "--output" {
			return errors.New("ysoserial requires --list or --output <file> <gadget> <command>")
		}
		output := filepath.Clean(req.Args[1])
		if output == "." || output == string(os.PathSeparator) {
			return errors.New("ysoserial output must name a file")
		}
		if filepath.IsAbs(output) {
			if req.WorkingDirectory == "" || !pathWithin(req.WorkingDirectory, output) {
				return errors.New("ysoserial output must be inside the job working directory")
			}
		} else if output == ".." || strings.HasPrefix(output, ".."+string(os.PathSeparator)) {
			return errors.New("ysoserial output must not escape the job working directory")
		}
	}
	if req.Tool == "psql" || req.Tool == "mysql" {
		combined := strings.ToLower(strings.Join(req.Args, "\n") + "\n" + req.Stdin)
		padded := " " + strings.Join(strings.Fields(combined), " ") + " "
		localCommand := strings.Contains(combined, `\!`) ||
			strings.Contains(padded, " copy ") && strings.Contains(padded, " program ")
		for _, statement := range strings.FieldsFunc(combined, func(r rune) bool { return r == '\n' || r == ';' }) {
			statement = strings.TrimSpace(statement)
			if statement == "system" || strings.HasPrefix(statement, "system ") {
				localCommand = true
			}
		}
		if localCommand {
			return fmt.Errorf("%s local process-execution commands are disabled", req.Tool)
		}
	}
	return nil
}

func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(target))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func validateProxyConfig(rawURL, caPEM string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		if caPEM != "" {
			return errors.New("proxy CA requires a proxy URL")
		}
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return errors.New("proxy URL must include a valid host")
	}
	switch u.Scheme {
	case "http", "https", "socks5":
	default:
		return errors.New("proxy URL scheme must be http, https, or socks5")
	}
	if len(caPEM) > maxProxyCAPEM {
		return fmt.Errorf("proxy CA exceeds %d bytes", maxProxyCAPEM)
	}
	if caPEM != "" {
		block, rest := pem.Decode([]byte(caPEM))
		if block == nil || block.Type != "CERTIFICATE" || len(strings.TrimSpace(string(rest))) != 0 {
			return errors.New("proxy CA must contain one PEM certificate")
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return errors.New("proxy CA certificate is invalid")
		}
	}
	return nil
}

func validateWorkingDirectory(workDir, sharedWorkspace string) error {
	if workDir == "" {
		return nil
	}
	if sharedWorkspace == "" {
		return errors.New("working_directory requires a configured shared workspace")
	}
	target := filepath.Clean(workDir)
	if !filepath.IsAbs(target) {
		return errors.New("working_directory must be absolute")
	}
	rel, err := filepath.Rel(sharedWorkspace, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("working_directory is outside the shared workspace")
	}
	cur := sharedWorkspace
	if rel != "." {
		for _, component := range strings.Split(rel, string(os.PathSeparator)) {
			cur = filepath.Join(cur, component)
			info, statErr := os.Lstat(cur)
			if statErr != nil {
				return fmt.Errorf("inspect working_directory: %w", statErr)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("working_directory must not contain symlinks")
			}
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("inspect working_directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("working_directory is not a directory")
	}
	return nil
}

func (s *Server) execute(j *job, tool toolrunnerapi.Tool, timeoutSeconds int) {
	timeout := defaultTimeout
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	j.mu.Lock()
	j.cancel = cancel
	wasCanceled := j.cancelKind == "canceled"
	j.mu.Unlock()
	if wasCanceled {
		cancel()
	}
	defer cancel()

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		j.mu.RLock()
		cancelKind := j.cancelKind
		j.mu.RUnlock()
		if cancelKind == "canceled" {
			j.finish("canceled", nil, nil)
		} else {
			j.finish("timed_out", nil, ctx.Err())
		}
		return
	}

	jobDir := filepath.Join(s.cfg.Workspace, "jobs", j.info.ID)
	if err := os.MkdirAll(jobDir, 0o700); err != nil {
		j.finish("failed", nil, err)
		return
	}
	proxyCAPath := ""
	if j.proxyCAPEM != "" {
		proxyCAPath = filepath.Join(jobDir, "capture-ca.pem")
		if err := os.WriteFile(proxyCAPath, []byte(j.proxyCAPEM), 0o600); err != nil {
			j.finish("failed", nil, fmt.Errorf("write capture proxy CA: %w", err))
			return
		}
	}
	if j.info.Tool == "netexec" {
		if err := os.CopyFS(filepath.Join(jobDir, ".nxc"), os.DirFS("/opt/security-tools/netexec-home/.nxc")); err != nil {
			j.finish("failed", nil, fmt.Errorf("initialize NetExec workspace: %w", err))
			return
		}
	}

	j.mu.Lock()
	j.info.Status = "running"
	j.info.StartedAt = time.Now().UTC().Format(time.RFC3339Nano)
	j.mu.Unlock()

	args := append([]string(nil), j.info.Args...)
	if j.info.Tool == "nuclei" && needsBundledNucleiTemplates(args) {
		args = append(args, "-t", "/opt/security-tools/nuclei-templates")
	}
	if j.info.Tool == "bbot" && needsBBOTNoDeps(args) {
		args = append(args, "--no-deps")
	}
	if j.info.Tool == "kiterunner" && needsKiterunnerSafeHeader(args) {
		// Kiterunner otherwise sends x-forwarded-for: 127.0.0.1 by default,
		// which can accidentally exercise a trust-header bypass. Supplying any
		// explicit -H replaces that hidden default in pflag.
		args = append(args, "-H", "User-Agent: Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36")
	}
	cmd := exec.CommandContext(ctx, tool.Binary, args...)
	cmd.Dir = jobDir
	if j.workDir != "" {
		cmd.Dir = j.workDir
	}
	pythonPackages := filepath.Join(s.cfg.Workspace, "python-packages")
	pythonPath := pythonPackages + ":/opt/security-tools/python"
	if j.info.Tool == "bbot" {
		// Keep BBOT's hashed virtual environment isolated from optional packages
		// installed by task scripts in the shared workspace.
		pythonPath = ""
	}
	cmd.Env = []string{
		"PATH=" + filepath.Join(pythonPackages, "bin") + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=" + jobDir,
		"TMPDIR=" + jobDir,
		"PYTHONPATH=" + pythonPath,
		"PIP_TARGET=" + pythonPackages,
		"PIP_DISABLE_PIP_VERSION_CHECK=1",
		"PIP_NO_CACHE_DIR=1",
		"PIP_NO_INPUT=1",
		"PIP_CONFIG_FILE=/dev/null",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	if j.proxyURL != "" {
		cmd.Env = append(cmd.Env,
			"HTTP_PROXY="+j.proxyURL,
			"HTTPS_PROXY="+j.proxyURL,
			"http_proxy="+j.proxyURL,
			"https_proxy="+j.proxyURL,
			"ALL_PROXY="+j.proxyURL,
			"all_proxy="+j.proxyURL,
			"NODE_USE_ENV_PROXY=1",
		)
	}
	if proxyCAPath != "" {
		cmd.Env = append(cmd.Env,
			"SSL_CERT_FILE="+proxyCAPath,
			"CURL_CA_BUNDLE="+proxyCAPath,
			"REQUESTS_CA_BUNDLE="+proxyCAPath,
			"GIT_SSL_CAINFO="+proxyCAPath,
			"NODE_EXTRA_CA_CERTS="+proxyCAPath,
		)
	}
	cmd.Stdin = strings.NewReader(j.stdin)
	cmd.Stdout = &j.output
	cmd.Stderr = &j.output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	err := cmd.Run()
	var code *int
	if cmd.ProcessState != nil {
		value := cmd.ProcessState.ExitCode()
		code = &value
	}

	j.mu.RLock()
	cancelKind := j.cancelKind
	j.mu.RUnlock()
	switch {
	case cancelKind == "canceled":
		j.finish("canceled", code, nil)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		j.finish("timed_out", code, ctx.Err())
	case err != nil:
		j.finish("failed", code, err)
	default:
		j.finish("succeeded", code, nil)
	}
}

func needsBundledNucleiTemplates(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-t", "-templates", "--templates", "-version", "--version", "-update", "-up", "-update-templates", "-ut", "-validate":
			return false
		}
	}
	return true
}

func needsBBOTNoDeps(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--no-deps", "--help", "-h", "--version", "-v", "--list-modules", "-l", "--list-flags":
			return false
		}
	}
	return true
}

func needsKiterunnerSafeHeader(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-H", "--header", "--help", "-h", "version":
			return false
		}
	}
	return true
}

func (j *job) finish(status string, code *int, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.info.Status = status
	j.info.ExitCode = code
	j.info.FinishedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err != nil {
		j.info.Error = err.Error()
	}
}

func (j *job) snapshot(withOutput bool) toolrunnerapi.Job {
	j.mu.RLock()
	info := j.info
	j.mu.RUnlock()
	info.Args = append([]string(nil), info.Args...)
	output, total, limited := j.output.snapshot()
	info.OutputBytes = total
	info.OutputLimited = limited
	if withOutput {
		info.Output = output
	}
	return info
}

func (s *Server) find(id string) (*job, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	return j, ok
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	j, ok := s.find(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("job not found"))
		return
	}
	writeJSON(w, http.StatusOK, j.snapshot(false))
}

func (s *Server) output(w http.ResponseWriter, r *http.Request) {
	j, ok := s.find(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("job not found"))
		return
	}
	writeJSON(w, http.StatusOK, j.snapshot(true))
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	j, ok := s.find(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("job not found"))
		return
	}
	j.mu.Lock()
	if !toolrunnerapi.Terminal(j.info.Status) {
		j.cancelKind = "canceled"
		if j.cancel != nil {
			j.cancel()
		}
	}
	j.mu.Unlock()
	writeJSON(w, http.StatusOK, j.snapshot(false))
}

func decodeJSON(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func randomID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate job id: %w", err)
	}
	return "job_" + hex.EncodeToString(raw[:]), nil
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, toolrunnerapi.ErrorResponse{Error: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
