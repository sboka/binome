package mcp

import (
	"context"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"binome/internal/model"
	ssh_pkg "binome/internal/ssh"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

const asyncTaskDir = "/tmp/binome-tasks"
const asyncTaskSubdir = "binome-tasks"
const asyncTaskDirEnv = "BINOME_ASYNC_TASK_DIR"
const asyncShmMinMBEnv = "BINOME_ASYNC_SHM_MIN_MB"
const defaultAsyncShmMinMB = 32
const asyncTaskMaxEntries = 200
const asyncBatchMaxEntries = 100

const taskIDPattern = "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"

const pruneStaleTasksSnippet = `(find "$DIR" -type f -name '*.pid' -mtime +0 2>/dev/null | while IFS= read -r _f; do _op=$(cat "$_f" 2>/dev/null); if [ -z "$_op" ] || ! kill -0 "$_op" 2>/dev/null; then _b=${_f%.pid}; rm -f "$_b.pid" "$_b.out" "$_b.rc" "$_b.cmd" 2>/dev/null; fi; done) >/dev/null 2>&1 || true`

type AsyncTask struct {
	ID         string `json:"id"`
	Kind       string `json:"kind,omitempty"` // "", "exec", "upload", or "transfer"
	BatchID    string `json:"batch_id,omitempty"`
	SessionID  string `json:"session_id"`
	Host       string `json:"host"`
	Command    string `json:"command"`
	Status     string `json:"status"`
	PID        string `json:"pid"`
	OutputPath string `json:"output_path"`
	Storage    string `json:"storage,omitempty"`
	StartedAt  string `json:"started_at"`

	// File transfer task metadata (used when Kind is "upload" or "download").
	Source           string             `json:"source,omitempty"`
	Destination      string             `json:"destination,omitempty"`
	TotalBytes       int64              `json:"total_bytes,omitempty"`
	bytesTransferred atomic.Int64       // live progress counter
	SHA256           string             `json:"sha256,omitempty"`
	BackupPath       string             `json:"backup_path,omitempty"`
	Mode             string             `json:"mode,omitempty"`
	DurationMs       int64              `json:"duration_ms,omitempty"`
	CompletedAt      string             `json:"completed_at,omitempty"`
	Error            string             `json:"error,omitempty"`
	startedTime      time.Time          // wall clock start for live duration_ms
	cancel           context.CancelFunc // cancels in-flight transfer goroutine
	seq              int64
}

func (t *AsyncTask) isTransfer() bool {
	return t.Kind == "upload" || t.Kind == "transfer" || t.Kind == "download"
}

func (t *AsyncTask) transferStatusMap() map[string]interface{} {
	transferred := t.bytesTransferred.Load()
	running := t.Status == "running"
	durationMs := t.DurationMs
	if running && !t.startedTime.IsZero() {
		durationMs = time.Since(t.startedTime).Milliseconds()
	}
	m := map[string]interface{}{
		"task_id":           t.ID,
		"kind":              t.Kind,
		"status":            t.Status,
		"running":           running,
		"host":              t.Host,
		"session_id":        t.SessionID,
		"source":            t.Source,
		"destination":       t.Destination,
		"bytes_transferred": transferred,
		"total_bytes":       t.TotalBytes,
		"duration_ms":       durationMs,
		"started_at":        t.StartedAt,
	}
	if t.TotalBytes > 0 {
		pct := float64(transferred) * 100.0 / float64(t.TotalBytes)
		if pct > 100 {
			pct = 100
		}
		m["percent"] = math.Round(pct*100) / 100
	}
	if t.SHA256 != "" {
		m["sha256"] = t.SHA256
	}
	if t.BackupPath != "" {
		m["backup_path"] = t.BackupPath
	}
	if t.Mode != "" {
		m["mode"] = t.Mode
	}
	if t.CompletedAt != "" {
		m["completed_at"] = t.CompletedAt
	}
	if t.Error != "" {
		m["error"] = t.Error
	}
	return m
}

type AsyncBatchEntry struct {
	SessionID  string `json:"session_id"`
	Host       string `json:"host"`
	TaskID     string `json:"task_id,omitempty"`
	PID        string `json:"pid,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
	LaunchErr  string `json:"error,omitempty"`
}

type AsyncBatch struct {
	ID        string            `json:"batch_id"`
	Command   string            `json:"command"`
	StartedAt string            `json:"started_at"`
	Entries   []AsyncBatchEntry `json:"entries"`
	seq       int64
}
func (t *AsyncTask) snapshot() map[string]interface{} {
	m := map[string]interface{}{
		"id":          t.ID,
		"session_id":  t.SessionID,
		"host":        t.Host,
		"command":     truncateSummary(t.Command, 120),
		"status":      t.Status,
		"pid":         t.PID,
		"output_path": t.OutputPath,
		"started_at":  t.StartedAt,
	}
	if t.Kind != "" {
		m["kind"] = t.Kind
	}
	if t.BatchID != "" {
		m["batch_id"] = t.BatchID
	}
	if t.Storage != "" {
		m["storage"] = t.Storage
	}
	if t.isTransfer() {
		m["source"] = t.Source
		m["destination"] = t.Destination
		m["bytes_transferred"] = t.bytesTransferred.Load()
		m["total_bytes"] = t.TotalBytes
		if t.SHA256 != "" {
			m["sha256"] = t.SHA256
		}
		if t.Error != "" {
			m["error"] = t.Error
		}
	}
	return m
}

func (s *Server) cancelAllTransferTasks() {
	s.tasksMu.Lock()
	var cancels []context.CancelFunc
	for _, t := range s.tasks {
		if t.isTransfer() && t.cancel != nil && t.Status == "running" {
			cancels = append(cancels, t.cancel)
		}
	}
	s.tasksMu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func shq(v string) string {
	return strings.ReplaceAll(v, "'", "'\\''")
}

func asyncTaskDirOverride() string {
	v := strings.TrimSpace(os.Getenv(asyncTaskDirEnv))
	if v == "" {
		return ""
	}
	if v != "/" {
		v = strings.TrimRight(v, "/")
	}
	return v
}

func asyncShmMinMB() int {
	raw := strings.TrimSpace(os.Getenv(asyncShmMinMBEnv))
	if raw == "" {
		return defaultAsyncShmMinMB
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return defaultAsyncShmMinMB
	}
	return n
}

func asyncDefaultRoot() string {
	if override := asyncTaskDirOverride(); override != "" {
		return override
	}
	return asyncTaskDir
}

func classifyTaskStorage(basePath, reportedStorage string) string {
	switch strings.ToLower(strings.TrimSpace(reportedStorage)) {
	case "ram":
		return "ram"
	case "disk":
		return "disk"
	}
	if basePath == "/dev/shm" || strings.HasPrefix(basePath, "/dev/shm/") ||
		strings.HasPrefix(basePath, "/run/") || strings.HasPrefix(basePath, "/var/run/") {
		return "ram"
	}
	return "disk"
}

func buildResolveRootSnippet(override string, minShmMB int) string {
	if override != "" {
		return fmt.Sprintf("R='%s'; _S=''", shq(override))
	}
	minKB := minShmMB * 1024
	return fmt.Sprintf(
		"R=''; _S=''; "+
			"if [ -n \"$%s\" ]; then R=\"$%s\"; "+
			"else "+
			"if [ -d /dev/shm ] && [ -w /dev/shm ]; then "+
			"_a=$(df -Pk /dev/shm 2>/dev/null | (read _h && read _f _b _u _av _r && printf %%s \"$_av\")); "+
			"case \"$_a\" in ''|*[!0-9]*) ;; *) [ \"$_a\" -ge %d ] && { R=/dev/shm/%s; _S=ram; } ;; esac; "+
			"fi; "+
			"if [ -z \"$R\" ] && [ -n \"$XDG_RUNTIME_DIR\" ] && [ -d \"$XDG_RUNTIME_DIR\" ] && [ -w \"$XDG_RUNTIME_DIR\" ]; then "+
			"R=\"$XDG_RUNTIME_DIR/%s\"; _S=ram; "+
			"fi; "+
			"if [ -z \"$R\" ]; then R=%s; _S=disk; fi; "+
			"fi",
		asyncTaskDirEnv, asyncTaskDirEnv, minKB, asyncTaskSubdir, asyncTaskSubdir, asyncTaskDir,
	)
}

func buildLaunchCommand(sessSlug, taskID, command, innerFull string) string {
	override := asyncTaskDirOverride()
	resolveRoot := buildResolveRootSnippet(override, asyncShmMinMB())
	mkdirStmt := fmt.Sprintf(
		"DIR=\"$R/%s\"; mkdir -p \"$DIR\" 2>/dev/null || { R=%s; _S=disk; DIR=\"$R/%s\"; mkdir -p \"$DIR\"; }",
		sessSlug, asyncTaskDir, sessSlug,
	)
	if override != "" {
		mkdirStmt = fmt.Sprintf("DIR=\"$R/%s\"; mkdir -p \"$DIR\"", sessSlug)
	}
	return fmt.Sprintf(
		"%s; %s; %s; B=\"$DIR/%s\"; printf %%s '%s' > \"$B.cmd\"; _BINOME_B=\"$B\" nohup sh -c '%s' > \"$B.out\" 2>&1 & _P=$!; printf '%%s\\n' \"$_P\" > \"$B.pid\"; printf '%%s\\n%%s\\n%%s\\n' \"$_P\" \"$B\" \"$_S\"",
		resolveRoot, mkdirStmt, pruneStaleTasksSnippet, taskID, shq(command), shq(innerFull),
	)
}

func buildLocateTaskSnippet(sessSlug, taskID string) string {
	rel := fmt.Sprintf("%s/%s", sessSlug, taskID)
	override := asyncTaskDirOverride()
	candidates := make([]string, 0, 5)
	if override != "" {
		candidates = append(candidates, fmt.Sprintf("'%s'", shq(override)))
	}
	candidates = append(candidates,
		fmt.Sprintf("\"$%s\"", asyncTaskDirEnv),
		"/dev/shm/"+asyncTaskSubdir,
		fmt.Sprintf("\"${XDG_RUNTIME_DIR:+$XDG_RUNTIME_DIR/%s}\"", asyncTaskSubdir),
		asyncTaskDir,
	)
	return fmt.Sprintf(
		"D=''; for _r in %s; do [ -n \"$_r\" ] && [ -f \"$_r/%s.pid\" ] && { D=\"$_r/%s\"; break; }; done",
		strings.Join(candidates, " "), rel, rel,
	)
}

func buildProbeCommand(sessSlug, taskID string, maxBytes int) string {
	locate := buildLocateTaskSnippet(sessSlug, taskID)
	return fmt.Sprintf(
		"%s; if [ -z \"$D\" ]; then echo '##NOFILE##'; exit 0; fi; printf '##PATH##%%s\\n' \"$D\"; P=$(cat \"$D.pid\" 2>/dev/null); if kill -0 \"$P\" 2>/dev/null; then echo '##RUNNING##'; else echo '##FINISHED##'; if [ -f \"$D.rc\" ]; then cat \"$D.rc\"; fi; fi; tail -c %d \"$D.out\" 2>/dev/null",
		locate, maxBytes,
	)
}

func buildCancelCommand(sessSlug, taskID string) string {
	locate := buildLocateTaskSnippet(sessSlug, taskID)
	return fmt.Sprintf(
		"%s; if [ -z \"$D\" ]; then echo NOFILE; exit 0; fi; P=$(cat \"$D.pid\" 2>/dev/null); if kill -0 \"$P\" 2>/dev/null; then kill \"$P\" 2>/dev/null; sleep 0.3; kill -9 \"$P\" 2>/dev/null; echo CANCELLED $P; else echo NOTRUNNING $P; fi",
		locate,
	)
}

func parseLaunchOutput(out, defaultBase string) (pid, base, storage string) {
	normalized := strings.ReplaceAll(out, "\r\n", "\n")
	lines := strings.Split(strings.TrimSpace(normalized), "\n")
	if len(lines) == 0 {
		return "", defaultBase, classifyTaskStorage(defaultBase, "")
	}
	pid = strings.TrimSpace(lines[0])
	base = defaultBase
	if len(lines) >= 2 {
		if candidate := strings.TrimSpace(lines[1]); strings.HasPrefix(candidate, "/") {
			base = candidate
		}
	}
	reportedStorage := ""
	if len(lines) >= 3 {
		reportedStorage = strings.TrimSpace(lines[2])
	}
	storage = classifyTaskStorage(base, reportedStorage)
	return pid, base, storage
}

func validTaskID(id string) bool {
	re, err := regexp.Compile(taskIDPattern)
	return err == nil && re.MatchString(id)
}

func sanitizeID(s string) string {
	lower := strings.ToLower(s)
	re, err := regexp.Compile("[^a-z0-9-]")
	if err != nil {
		return lower
	}
	return re.ReplaceAllString(lower, "-")
}

func isPID(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	trimmed := strings.TrimSpace(s)
	if idx := strings.IndexAny(trimmed, "\r\n"); idx >= 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func execOut(r *ssh_pkg.ExecResult) string {
	if r == nil {
		return ""
	}
	return r.Stdout
}

func (s *Server) taskPaths(hostOrID, taskID string) (*ssh.Client, string, string, string, string, error) {
	if !validTaskID(taskID) {
		return nil, "", hostOrID, "", "", fmt.Errorf("invalid task_id: must be a canonical UUID")
	}
	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, "", "", err
	}
	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)
	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, "", "", err
	}
	sessSlug := sanitizeID(sess.ID)
	defaultBase := fmt.Sprintf("%s/%s/%s", asyncDefaultRoot(), sessSlug, taskID)
	return client, sess.ID, target, sessSlug, defaultBase, nil
}

func (s *Server) taskStart(hostOrID, command, cwd string, launchTimeout time.Duration) (interface{}, string, string, error) {
	if err := s.guardrails.ValidateCommand(command); err != nil {
		return nil, "", hostOrID, err
	}
	if strings.TrimSpace(command) == "" {
		return nil, "", hostOrID, fmt.Errorf("command cannot be empty")
	}

	sess, err := s.store.ResolveSession(hostOrID)
	if err != nil {
		return nil, "", hostOrID, err
	}
	return s.taskStartForSession(sess, command, cwd, launchTimeout, "")
}

func (s *Server) taskStartForSession(sess *model.Session, command, cwd string, launchTimeout time.Duration, batchID string) (interface{}, string, string, error) {
	if launchTimeout <= 0 {
		launchTimeout = 30 * time.Second
	}
	if launchTimeout > 120*time.Second {
		launchTimeout = 120 * time.Second
	}

	target := fmt.Sprintf("%s (%s:%d)", sess.Name, sess.Host, sess.Port)
	client, err := s.pool.GetClient(sess)
	if err != nil {
		return nil, sess.ID, target, err
	}

	id := uuid.New().String()
	sessSlug := sanitizeID(sess.ID)
	defaultBase := fmt.Sprintf("%s/%s/%s", asyncDefaultRoot(), sessSlug, id)

	var inner string
	if trimmed := strings.TrimSpace(cwd); trimmed != "" {
		inner = fmt.Sprintf("cd -- '%s' && ( %s )", shq(trimmed), command)
	} else {
		inner = command
	}
	innerFull := fmt.Sprintf("%s; echo $? > \"$_BINOME_B.rc\"", inner)

	launch := buildLaunchCommand(sessSlug, id, command, innerFull)
	execRes, err := ssh_pkg.ExecCommand(client, launch, "", launchTimeout)
	pid, base, storage := parseLaunchOutput(execOut(execRes), defaultBase)
	if (err != nil && execRes == nil) || !isPID(pid) {
		detail := ""
		if execRes != nil {
			detail = truncateSummary(strings.TrimSpace(execRes.Stdout+" "+execRes.Stderr), 200)
		} else if err != nil {
			detail = truncateSummary(err.Error(), 200)
		}
		return nil, sess.ID, target, fmt.Errorf("failed to launch detached task: %s", detail)
	}

	task := &AsyncTask{
		ID:         id,
		BatchID:    batchID,
		SessionID:  sess.ID,
		Host:       target,
		Command:    command,
		Status:     "running",
		PID:        pid,
		OutputPath: base + ".out",
		Storage:    storage,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		seq:        s.nextTaskSeq(),
	}

	s.tasksMu.Lock()
	s.tasks[id] = task
	s.pruneTasks()
	s.tasksMu.Unlock()

	return map[string]interface{}{
		"task_id":        id,
		"status":         "running",
		"pid":            pid,
		"output_path":    base + ".out",
		"exit_code_path": base + ".rc",
		"storage":        storage,
		"hint":           "Poll ssh_get_task(task_id, host_or_id) for progress; ssh_cancel_task kills the remote PID.",
	}, sess.ID, target, nil
}

func (s *Server) taskGet(hostOrID, taskID string, maxBytes int) (interface{}, string, string, error) {
	if !validTaskID(taskID) {
		return nil, "", hostOrID, fmt.Errorf("invalid task_id: must be a canonical UUID")
	}

	// Check in-memory transfer tasks first (no remote shell probe needed).
	s.tasksMu.Lock()
	if t := s.tasks[taskID]; t != nil && t.isTransfer() {
		res := t.transferStatusMap()
		sessID := t.SessionID
		target := t.Host
		s.tasksMu.Unlock()
		return res, sessID, target, nil
	}
	s.tasksMu.Unlock()

	if maxBytes <= 0 {
		maxBytes = 8192
	}
	if maxBytes > 65536 {
		maxBytes = 65536
	}
	client, sessID, target, sessSlug, defaultBase, err := s.taskPaths(hostOrID, taskID)
	if err != nil {
		return nil, sessID, target, err
	}

	probe := buildProbeCommand(sessSlug, taskID, maxBytes)

	execRes, err := ssh_pkg.ExecCommand(client, probe, "", 30*time.Second)
	if err != nil && execRes == nil {
		return nil, sessID, target, err
	}
	out := strings.ReplaceAll(execRes.Stdout, "\r\n", "\n")
	if strings.HasPrefix(out, "##NOFILE##") {
		return nil, sessID, target, fmt.Errorf("task not found on this host (no .pid for task_id)")
	}

	resolvedBase := defaultBase
	if strings.HasPrefix(out, "##PATH##") {
		if nl := strings.IndexByte(out, '\n'); nl >= 0 {
			if candidate := strings.TrimSpace(strings.TrimPrefix(out[:nl], "##PATH##")); strings.HasPrefix(candidate, "/") {
				resolvedBase = candidate
			}
			out = out[nl+1:]
		}
	} else {
		s.tasksMu.Lock()
		if t := s.tasks[taskID]; t != nil && strings.HasSuffix(t.OutputPath, ".out") {
			resolvedBase = strings.TrimSuffix(t.OutputPath, ".out")
		}
		s.tasksMu.Unlock()
	}

	running := strings.HasPrefix(out, "##RUNNING##")
	exitCode := int64(-1)
	exitKnown := false
	var status string
	if running {
		status = "running"
	} else {
		rest := strings.TrimPrefix(out, "##FINISHED##\n")
		rcLine := firstLine(rest)
		if isPID(rcLine) {
			exitCode = int64(parseUnsigned(rcLine))
			exitKnown = true
		}
		if exitKnown && exitCode != 0 {
			status = "failed"
		} else if exitKnown {
			status = "completed"
		} else {
			status = "finished"
		}
	}

	storage := classifyTaskStorage(resolvedBase, "")
	s.tasksMu.Lock()
	if t := s.tasks[taskID]; t != nil {
		t.Status = status
		t.OutputPath = resolvedBase + ".out"
		if t.Storage == "" {
			t.Storage = storage
		} else {
			storage = t.Storage
		}
	}
	s.tasksMu.Unlock()

	return map[string]interface{}{
		"task_id":     taskID,
		"status":      status,
		"running":     running,
		"exit_code":   exitCode,
		"exit_known":  exitKnown,
		"output_path": resolvedBase + ".out",
		"storage":     storage,
		"tail":        truncateSummary(strings.TrimSpace(bodyTail(out)), 4000),
	}, sessID, target, nil
}

func bodyTail(out string) string {
	for _, marker := range []string{"##RUNNING##", "##FINISHED##"} {
		if strings.HasPrefix(out, marker) {
			out = strings.TrimPrefix(out, marker)
			out = strings.TrimPrefix(out, "\n")
			break
		}
	}
	if nl := strings.IndexByte(out, '\n'); nl >= 0 && isPID(strings.TrimSpace(out[:nl])) && !strings.Contains(out, "##") {
		out = out[nl+1:]
	}
	return out
}

func parseUnsigned(s string) uint64 {
	v := uint64(0)
	for _, c := range s {
		if c < '0' || c > '9' {
			return v
		}
		v = v*10 + uint64(c-'0')
	}
	return v
}

func (s *Server) taskCancel(hostOrID, taskID string) (interface{}, string, string, error) {
	if !validTaskID(taskID) {
		return nil, "", hostOrID, fmt.Errorf("invalid task_id: must be a canonical UUID")
	}

	// Check in-memory transfer tasks first.
	s.tasksMu.Lock()
	if t := s.tasks[taskID]; t != nil && t.isTransfer() {
		wasRunning := t.Status == "running"
		cancelFn := t.cancel
		if wasRunning {
			t.Status = "cancelled"
			t.CompletedAt = time.Now().UTC().Format(time.RFC3339)
			if !t.startedTime.IsZero() {
				t.DurationMs = time.Since(t.startedTime).Milliseconds()
			}
		}
		sessID := t.SessionID
		target := t.Host
		status := t.Status
		transferred := t.bytesTransferred.Load()
		s.tasksMu.Unlock()

		if wasRunning && cancelFn != nil {
			cancelFn()
		}
		return map[string]interface{}{
			"task_id":           taskID,
			"kind":              t.Kind,
			"cancelled":         wasRunning,
			"already_finished":  !wasRunning,
			"status":            status,
			"bytes_transferred": transferred,
			"detail":            fmt.Sprintf("transfer %s (%s)", taskID, status),
		}, sessID, target, nil
	}
	s.tasksMu.Unlock()

	client, sessID, target, sessSlug, _, err := s.taskPaths(hostOrID, taskID)
	if err != nil {
		return nil, sessID, target, err
	}
	killCmd := buildCancelCommand(sessSlug, taskID)

	execRes, err := ssh_pkg.ExecCommand(client, killCmd, "", 15*time.Second)
	if err != nil && execRes == nil {
		return nil, sessID, target, err
	}
	out := strings.TrimSpace(execOut(execRes))
	cancelled := strings.HasPrefix(out, "CANCELLED")
	notRunning := strings.HasPrefix(out, "NOTRUNNING")
	if !cancelled && !notRunning {
		return nil, sessID, target, fmt.Errorf("cancel failed: %s", truncateSummary(out, 200))
	}

	s.tasksMu.Lock()
	if t := s.tasks[taskID]; t != nil {
		t.Status = "cancelled"
	}
	s.tasksMu.Unlock()

	return map[string]interface{}{
		"task_id":    taskID,
		"cancelled":  cancelled,
		"already_finished": notRunning,
		"detail":     out,
	}, sessID, target, nil
}

func (s *Server) taskList(limit int) (interface{}, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 500 {
		limit = 500
	}
	s.tasksMu.Lock()
	all := make([]*AsyncTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		all = append(all, t)
	}
	all = sortBySeqDesc(all)
	allocCap := limit
	if len(all) < allocCap {
		allocCap = len(all)
	}
	out := make([]map[string]interface{}, 0, allocCap)
	for _, t := range all {
		if len(out) >= limit {
			break
		}
		out = append(out, t.snapshot())
	}
	s.tasksMu.Unlock()
	return out, nil
}

func sortBySeqDesc(items []*AsyncTask) []*AsyncTask {
	sorted := items
	for i := 1; i < len(sorted); i++ {
		j := i
		for j > 0 && sorted[j-1].seq < sorted[j].seq {
			tmp := sorted[j-1]
			sorted[j-1] = sorted[j]
			sorted[j] = tmp
			j--
		}
	}
	return sorted
}

func (s *Server) nextTaskSeq() int64 {
	s.tasksMu.Lock()
	s.taskSeq++
	seq := s.taskSeq
	s.tasksMu.Unlock()
	return seq
}

func (s *Server) pruneTasks() {
	if len(s.tasks) <= asyncTaskMaxEntries {
		return
	}
	for len(s.tasks) > asyncTaskMaxEntries {
		victim := ""
		lowest := int64(-1)
		for id, t := range s.tasks {
			if t.Status != "running" && (victim == "" || t.seq < lowest) {
				victim = id
				lowest = t.seq
			}
		}
		if victim == "" {
			break
		}
		delete(s.tasks, victim)
	}
}

func (s *Server) pruneBatches() {
	if len(s.batches) <= asyncBatchMaxEntries {
		return
	}
	for len(s.batches) > asyncBatchMaxEntries {
		victim := ""
		lowest := int64(-1)
		for id, b := range s.batches {
			if victim == "" || b.seq < lowest {
				victim = id
				lowest = b.seq
			}
		}
		if victim == "" {
			break
		}
		delete(s.batches, victim)
	}
}

func clampConcurrency(n int) int {
	if n <= 0 {
		return 10
	}
	if n > 50 {
		return 50
	}
	return n
}

func (s *Server) taskMultiStart(args map[string]interface{}, launchTimeout time.Duration, maxConcurrency int) (interface{}, string, error) {
	cmd := strings.TrimSpace(firstStringArg(args, "command", "cmd"))
	if cmd == "" {
		return nil, "", fmt.Errorf("command is required")
	}
	if err := s.guardrails.ValidateCommand(cmd); err != nil {
		return nil, "", err
	}

	cwd, _ := args["cwd"].(string)
	targets, err := s.resolveMultiExecTargets(args)
	if err != nil {
		return nil, "", err
	}

	maxConcurrency = clampConcurrency(maxConcurrency)
	batchID := uuid.New().String()
	startedAt := time.Now().UTC().Format(time.RFC3339)

	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	entries := make([]AsyncBatchEntry, 0, len(targets))
	launched := make([]map[string]interface{}, 0, len(targets))
	failed := make([]map[string]interface{}, 0)
	targetNames := make([]string, 0, len(targets))

	for _, sess := range targets {
		targetNames = append(targetNames, sess.Name)
		wg.Add(1)
		go func(sess *model.Session) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, sessID, target, lErr := s.taskStartForSession(sess, cmd, cwd, launchTimeout, batchID)
			mu.Lock()
			defer mu.Unlock()
			if lErr != nil {
				entries = append(entries, AsyncBatchEntry{
					SessionID: sessID,
					Host:      target,
					LaunchErr: lErr.Error(),
				})
				failed = append(failed, map[string]interface{}{
					"host":       target,
					"session_id": sessID,
					"error":      lErr.Error(),
				})
				return
			}
			m, _ := res.(map[string]interface{})
			tid, _ := m["task_id"].(string)
			pid, _ := m["pid"].(string)
			outPath, _ := m["output_path"].(string)
			entries = append(entries, AsyncBatchEntry{
				SessionID:  sessID,
				Host:       target,
				TaskID:     tid,
				PID:        pid,
				OutputPath: outPath,
			})
			launched = append(launched, map[string]interface{}{
				"host":        target,
				"session_id":  sessID,
				"task_id":     tid,
				"pid":         pid,
				"output_path": outPath,
				"status":      "running",
			})
		}(sess)
	}
	wg.Wait()

	batch := &AsyncBatch{
		ID:        batchID,
		Command:   cmd,
		StartedAt: startedAt,
		Entries:   entries,
		seq:       s.nextTaskSeq(),
	}

	s.tasksMu.Lock()
	s.batches[batchID] = batch
	s.pruneBatches()
	s.tasksMu.Unlock()

	targetSummary := strings.Join(targetNames, ", ")
	if len(targetSummary) > 120 {
		targetSummary = fmt.Sprintf("%d hosts", len(targetNames))
	}

	return map[string]interface{}{
		"batch_id":       batchID,
		"command":        cmd,
		"total_hosts":    len(targets),
		"launched_count": len(launched),
		"failed_count":   len(failed),
		"launched":       launched,
		"failed":         failed,
		"hint":           "Poll ssh_get_batch(batch_id) for aggregate progress; ssh_cancel_batch(batch_id) cancels all running tasks.",
	}, targetSummary, nil
}

func (s *Server) taskBatchGet(batchID string, maxBytes, maxConcurrency int) (interface{}, string, error) {
	if !validTaskID(batchID) {
		return nil, batchID, fmt.Errorf("invalid batch_id: must be a canonical UUID")
	}
	s.tasksMu.Lock()
	batch := s.batches[batchID]
	var entries []AsyncBatchEntry
	var cmd, startedAt string
	if batch != nil {
		entries = append([]AsyncBatchEntry(nil), batch.Entries...)
		cmd = batch.Command
		startedAt = batch.StartedAt
	}
	s.tasksMu.Unlock()
	if batch == nil {
		return nil, batchID, fmt.Errorf("batch %q not found", batchID)
	}

	if maxBytes <= 0 {
		maxBytes = 4096
	}
	if maxBytes > 65536 {
		maxBytes = 65536
	}
	maxConcurrency = clampConcurrency(maxConcurrency)

	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	results := make([]map[string]interface{}, len(entries))
	runningCount := 0
	completedCount := 0
	failedCount := 0
	cancelledCount := 0
	launchFailedCount := 0

	for i, entry := range entries {
		if entry.LaunchErr != "" || entry.TaskID == "" {
			launchFailedCount++
			results[i] = map[string]interface{}{
				"host":       entry.Host,
				"session_id": entry.SessionID,
				"status":     "launch_failed",
				"running":    false,
				"error":      entry.LaunchErr,
			}
			continue
		}

		wg.Add(1)
		go func(idx int, e AsyncBatchEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _, _, err := s.taskGet(e.SessionID, e.TaskID, maxBytes)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failedCount++
				results[idx] = map[string]interface{}{
					"host":        e.Host,
					"session_id":  e.SessionID,
					"task_id":     e.TaskID,
					"status":      "error",
					"running":     false,
					"output_path": e.OutputPath,
					"error":       err.Error(),
				}
				return
			}
			m, _ := res.(map[string]interface{})
			st, _ := m["status"].(string)
			isRunning, _ := m["running"].(bool)

			// Preserve cancelled status if task was explicitly cancelled and is no longer running.
			s.tasksMu.Lock()
			if t := s.tasks[e.TaskID]; t != nil && t.Status == "cancelled" && !isRunning {
				st = "cancelled"
			}
			s.tasksMu.Unlock()

			switch st {
			case "running":
				runningCount++
			case "completed", "finished":
				completedCount++
			case "cancelled":
				cancelledCount++
			default:
				failedCount++
			}

			results[idx] = map[string]interface{}{
				"host":        e.Host,
				"session_id":  e.SessionID,
				"task_id":     e.TaskID,
				"status":      st,
				"running":     isRunning,
				"exit_code":   m["exit_code"],
				"exit_known":  m["exit_known"],
				"output_path": m["output_path"],
				"tail":        m["tail"],
			}
		}(i, entry)
	}
	wg.Wait()

	overall := "completed"
	if runningCount > 0 {
		overall = "running"
	} else if failedCount > 0 || launchFailedCount > 0 {
		overall = "failed"
	} else if cancelledCount > 0 && completedCount == 0 {
		overall = "cancelled"
	}

	return map[string]interface{}{
		"batch_id":      batchID,
		"command":       truncateSummary(cmd, 120),
		"started_at":    startedAt,
		"status":        overall,
		"total_hosts":   len(entries),
		"running":       runningCount,
		"completed":     completedCount,
		"failed":        failedCount,
		"cancelled":     cancelledCount,
		"launch_failed": launchFailedCount,
		"tasks":         results,
	}, fmt.Sprintf("batch %s (%d hosts)", batchID[:8], len(entries)), nil
}

func (s *Server) taskBatchCancel(batchID string, maxConcurrency int) (interface{}, string, error) {
	if !validTaskID(batchID) {
		return nil, batchID, fmt.Errorf("invalid batch_id: must be a canonical UUID")
	}
	s.tasksMu.Lock()
	batch := s.batches[batchID]
	var entries []AsyncBatchEntry
	if batch != nil {
		entries = append([]AsyncBatchEntry(nil), batch.Entries...)
	}
	s.tasksMu.Unlock()
	if batch == nil {
		return nil, batchID, fmt.Errorf("batch %q not found", batchID)
	}

	maxConcurrency = clampConcurrency(maxConcurrency)
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	results := make([]map[string]interface{}, len(entries))
	cancelledCount := 0
	alreadyFinishedCount := 0
	errorCount := 0

	for i, entry := range entries {
		if entry.LaunchErr != "" || entry.TaskID == "" {
			alreadyFinishedCount++
			results[i] = map[string]interface{}{
				"host":       entry.Host,
				"session_id": entry.SessionID,
				"cancelled":  false,
				"skipped":    true,
				"reason":     "launch_failed",
			}
			continue
		}

		wg.Add(1)
		go func(idx int, e AsyncBatchEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _, _, err := s.taskCancel(e.SessionID, e.TaskID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errorCount++
				results[idx] = map[string]interface{}{
					"host":       e.Host,
					"session_id": e.SessionID,
					"task_id":    e.TaskID,
					"cancelled":  false,
					"error":      err.Error(),
				}
				return
			}
			m, _ := res.(map[string]interface{})
			c, _ := m["cancelled"].(bool)
			af, _ := m["already_finished"].(bool)
			if c {
				cancelledCount++
			} else if af {
				alreadyFinishedCount++
			}
			results[idx] = map[string]interface{}{
				"host":             e.Host,
				"session_id":       e.SessionID,
				"task_id":          e.TaskID,
				"cancelled":        c,
				"already_finished": af,
				"detail":           m["detail"],
			}
		}(i, entry)
	}
	wg.Wait()

	return map[string]interface{}{
		"batch_id":               batchID,
		"total_hosts":            len(entries),
		"cancelled_count":        cancelledCount,
		"already_finished_count": alreadyFinishedCount,
		"error_count":            errorCount,
		"results":                results,
	}, fmt.Sprintf("batch %s (%d hosts)", batchID[:8], len(entries)), nil
}
