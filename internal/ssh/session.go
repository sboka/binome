package ssh

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"binome/internal/model"
	"golang.org/x/crypto/ssh"
)

// TerminalSession wraps an active SSH PTY session.
type TerminalSession struct {
	client      *ssh.Client
	session     *ssh.Session
	stdin       io.WriteCloser
	stdout      io.Reader
	mu          sync.Mutex
	onCwdChange func(newPath string)
	closed      bool
	lastCwd     string
	rollingBuf  []byte
}

// Connect establishes an SSH connection and allocates a PTY.
func Connect(sess *model.Session, cols, rows int, onCwd func(string)) (*TerminalSession, error) {
	config, err := buildSSHClientConfig(sess)
	if err != nil {
		return nil, fmt.Errorf("failed to build ssh config: %w", err)
	}

	addr := net.JoinHostPort(sess.Host, fmt.Sprintf("%d", sess.Port))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("ssh dial failed to %s: %w", addr, err)
	}

	sshSession, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to create ssh session: %w", err)
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 115200,
		ssh.TTY_OP_OSPEED: 115200,
	}

	if err := sshSession.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		sshSession.Close()
		client.Close()
		return nil, fmt.Errorf("request pty failed: %w", err)
	}

	stdin, err := sshSession.StdinPipe()
	if err != nil {
		sshSession.Close()
		client.Close()
		return nil, fmt.Errorf("stdin pipe failed: %w", err)
	}

	stdout, err := sshSession.StdoutPipe()
	if err != nil {
		sshSession.Close()
		client.Close()
		return nil, fmt.Errorf("stdout pipe failed: %w", err)
	}

	if err := sshSession.Shell(); err != nil {
		sshSession.Close()
		client.Close()
		return nil, fmt.Errorf("shell start failed: %w", err)
	}

	if cmd := strings.TrimSpace(sess.InitialCommand); cmd != "" {
		_, _ = stdin.Write([]byte(cmd + "\n"))
	}

	ts := &TerminalSession{
		client:      client,
		session:     sshSession,
		stdin:       stdin,
		stdout:      stdout,
		onCwdChange: onCwd,
	}

	return ts, nil
}

func (ts *TerminalSession) Resize(cols, rows int) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed || ts.session == nil {
		return nil
	}
	return ts.session.WindowChange(rows, cols)
}

func (ts *TerminalSession) Write(p []byte) (int, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed {
		return 0, io.EOF
	}
	return ts.stdin.Write(p)
}

var (
	osc7Regex   = regexp.MustCompile(`\x1b\]7;file://[^/]*([^\x1b\x07]+)[\x1b\x07]`)
	osc02Regex  = regexp.MustCompile(`\x1b\][02];(?:(?:.*?(?:([a-zA-Z0-9_.-]+)@))?[^:]*:\s*)?([/~][^\x07\x1b\r\n]+)[\x07\x1b]`)
	ansiRegex   = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\([B0]|\x1b\][^\x07\x1b]*[\x07\x1b\\]|\x1b[=>]`)
	promptRegex = regexp.MustCompile(`(?:^|[\r\n])(?:\[?([a-zA-Z0-9_.-]+)@)?[a-zA-Z0-9_.-]+[\s:]+([/~][^\s\]#$]*)[\]\s]*[#$]$`)
)

func parseCwdFromStream(chunk []byte) string {
	// 1. Direct OSC 7 sequence check (\033]7;file://host/path\033\ or \a)
	if bytes.Contains(chunk, []byte("\x1b]7;")) {
		matches := osc7Regex.FindAllSubmatch(chunk, -1)
		if len(matches) > 0 {
			last := matches[len(matches)-1]
			if len(last) > 1 {
				return string(last[1])
			}
		}
	}

	// 2. Direct OSC 0 / OSC 2 Window Title sequence check (\033]0;user@host: /path\a)
	// Standard on Ubuntu/Debian/Mint/Fedora prompts (emitted on every prompt redraw)
	if bytes.Contains(chunk, []byte("\x1b]0;")) || bytes.Contains(chunk, []byte("\x1b]2;")) {
		matches := osc02Regex.FindAllSubmatch(chunk, -1)
		if len(matches) > 0 {
			last := matches[len(matches)-1]
			if len(last) > 2 {
				user := string(last[1])
				rawPath := strings.TrimSpace(string(last[2]))
				if strings.HasPrefix(rawPath, "/") {
					return rawPath
				}
				if strings.HasPrefix(rawPath, "~") {
					home := "/root"
					if user != "" && user != "root" {
						home = "/home/" + user
					}
					if rawPath == "~" {
						return home
					}
					if strings.HasPrefix(rawPath, "~/") {
						return home + rawPath[1:]
					}
				}
			}
		}
	}

	// 3. Shell prompt heuristic check on tail of chunk (ANSI stripped first!)
	tail := chunk
	if len(tail) > 1024 {
		tail = tail[len(tail)-1024:]
	}

	clean := ansiRegex.ReplaceAll(tail, nil)
	cleanTrimmed := bytes.TrimRight(clean, " \t\r\n")
	if len(cleanTrimmed) > 0 && (cleanTrimmed[len(cleanTrimmed)-1] == '#' || cleanTrimmed[len(cleanTrimmed)-1] == '$') {
		matches := promptRegex.FindSubmatch(cleanTrimmed)
		if len(matches) > 2 {
			user := string(matches[1])
			rawPath := string(matches[2])

			if strings.HasPrefix(rawPath, "/") {
				return rawPath
			}
			if strings.HasPrefix(rawPath, "~") {
				home := "/root"
				if user != "" && user != "root" {
					home = "/home/" + user
				} else if user == "" && cleanTrimmed[len(cleanTrimmed)-1] == '#' {
					home = "/root"
				}
				if rawPath == "~" {
					return home
				}
				if strings.HasPrefix(rawPath, "~/") {
					return home + rawPath[1:]
				}
			}
		}
	}

	return ""
}

// StreamOutput reads terminal stdout and scans for OSC-7 and prompt current working directory sequences.
func (ts *TerminalSession) StreamOutput(writer io.Writer) error {
	buf := make([]byte, 8192)
	for {
		n, err := ts.stdout.Read(buf)
		if n > 0 {
			chunk := buf[:n]

			// Append to rolling buffer to catch sequences split across reads
			ts.mu.Lock()
			ts.rollingBuf = append(ts.rollingBuf, chunk...)
			if len(ts.rollingBuf) > 4096 {
				ts.rollingBuf = ts.rollingBuf[len(ts.rollingBuf)-4096:]
			}
			searchBuf := make([]byte, len(ts.rollingBuf))
			copy(searchBuf, ts.rollingBuf)
			ts.mu.Unlock()

			// Check for OSC 7, OSC 0/2 or shell prompt path reporting
			if cwd := parseCwdFromStream(searchBuf); cwd != "" && cwd != ts.lastCwd && ts.onCwdChange != nil {
				ts.lastCwd = cwd
				ts.onCwdChange(cwd)
			}

			// Forward raw bytes to WebSocket client
			if _, wErr := writer.Write(chunk); wErr != nil {
				return wErr
			}
		}
		if err != nil {
			return err
		}
	}
}

func (ts *TerminalSession) Close() error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed {
		return nil
	}
	ts.closed = true
	if ts.stdin != nil {
		ts.stdin.Close()
	}
	if ts.session != nil {
		ts.session.Close()
	}
	if ts.client != nil {
		ts.client.Close()
	}
	return nil
}

func (ts *TerminalSession) Client() *ssh.Client {
	return ts.client
}

func buildSSHClientConfig(sess *model.Session) (*ssh.ClientConfig, error) {
	var authMethods []ssh.AuthMethod

	if sess.Password != "" {
		authMethods = append(authMethods, ssh.Password(sess.Password))
	}

	// Key from content if provided
	if sess.KeyContent != "" {
		signer, err := parsePrivateKey([]byte(sess.KeyContent), sess.Passphrase)
		if err == nil {
			authMethods = append(authMethods, ssh.PublicKeys(signer))
		}
	}

	// Key from path
	if sess.KeyPath != "" {
		path := expandPath(sess.KeyPath)
		keyBytes, err := os.ReadFile(path)
		if err == nil {
			signer, err := parsePrivateKey(keyBytes, sess.Passphrase)
			if err == nil {
				authMethods = append(authMethods, ssh.PublicKeys(signer))
			}
		}
	}

	// Fallback to standard ~/.ssh keys if none specified
	if len(authMethods) == 0 {
		home, _ := os.UserHomeDir()
		defaultKeys := []string{"id_ed25519", "id_rsa"}
		for _, k := range defaultKeys {
			p := filepath.Join(home, ".ssh", k)
			b, err := os.ReadFile(p)
			if err == nil {
				signer, err := parsePrivateKey(b, "")
				if err == nil {
					authMethods = append(authMethods, ssh.PublicKeys(signer))
					break
				}
			}
		}
	}

	user := sess.Username
	if user == "" {
		user = "root"
	}

	return &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallbackFor(sess),
		Timeout:         10 * time.Second,
	}, nil
}

func parsePrivateKey(keyBytes []byte, passphrase string) (ssh.Signer, error) {
	if passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(passphrase))
	}
	return ssh.ParsePrivateKey(keyBytes)
}

func expandPath(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// DialClient establishes an authenticated *ssh.Client for non-interactive commands, SFTP, or telemetry.
func DialClient(sess *model.Session) (*ssh.Client, error) {
	config, err := buildSSHClientConfig(sess)
	if err != nil {
		return nil, fmt.Errorf("failed to build ssh config: %w", err)
	}
	port := sess.Port
	if port <= 0 {
		port = 22
	}
	addr := net.JoinHostPort(sess.Host, fmt.Sprintf("%d", port))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("ssh dial failed to %s: %w", addr, err)
	}
	return client, nil
}

// ExecResult represents the output and metrics of a non-interactive SSH command execution.
type ExecResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
}

func isWindowsDrivePath(p string) bool {
	if len(p) < 2 {
		return false
	}
	c := p[0]
	if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) || p[1] != ':' {
		return false
	}
	return len(p) == 2 || p[2] == '\\' || p[2] == '/'
}

// wrapCommandWithCWD prefixes command with a working-directory change.
// POSIX paths keep the exact `cd -- '<cwd>' && (<cmd>)` convention; unambiguous
// Windows drive paths (e.g. `C:\Users\...`) use `cd /d "<cwd>" && (<cmd>)` so
// Windows OpenSSH (cmd.exe) handles drive switches and spaces without failing.
func wrapCommandWithCWD(command, cwd string) string {
	trimmedCwd := strings.TrimSpace(cwd)
	if trimmedCwd == "" {
		return command
	}
	if isWindowsDrivePath(trimmedCwd) {
		winCwd := strings.ReplaceAll(trimmedCwd, "/", `\`)
		winCwd = strings.ReplaceAll(winCwd, `"`, `\"`)
		return fmt.Sprintf(`cd /d "%s" && (%s)`, winCwd, command)
	}
	escapedCwd := strings.ReplaceAll(trimmedCwd, "'", "'\\''")
	return fmt.Sprintf("cd -- '%s' && (%s)", escapedCwd, command)
}

// ExecCommand executes a shell command on an existing *ssh.Client with an optional working directory and timeout.
func ExecCommand(client *ssh.Client, command, cwd string, timeout time.Duration) (*ExecResult, error) {
	if client == nil {
		return nil, fmt.Errorf("ssh client is nil")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	sshSession, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create ssh session: %w", err)
	}
	defer sshSession.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	sshSession.Stdout = &stdoutBuf
	sshSession.Stderr = &stderrBuf

	fullCmd := wrapCommandWithCWD(command, cwd)

	start := time.Now()
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- sshSession.Run(fullCmd)
	}()

	var runErr error
	select {
	case runErr = <-doneCh:
	case <-time.After(timeout):
		_ = sshSession.Signal(ssh.SIGKILL)
		_ = sshSession.Close()
		return &ExecResult{
			Stdout:     stdoutBuf.String(),
			Stderr:     stderrBuf.String() + fmt.Sprintf("\n[command timed out after %s]", timeout),
			ExitCode:   124,
			DurationMs: time.Since(start).Milliseconds(),
		}, fmt.Errorf("command timed out after %s", timeout)
	}

	durationMs := time.Since(start).Milliseconds()
	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*ssh.ExitError); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			exitCode = -1
		}
	}

	return &ExecResult{
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrBuf.String(),
		ExitCode:   exitCode,
		DurationMs: durationMs,
	}, nil
}

// ClientPool maintains reusable SSH client connections keyed by session deterministic ID.
type ClientPool struct {
	mu        sync.Mutex
	dialLocks map[string]*sync.Mutex
	clients   map[string]*ssh.Client
	dials     int64 // total dials performed (instrumented for the fleet test)
}

// NewClientPool creates a new thread-safe SSH connection pool.
func NewClientPool() *ClientPool {
	return &ClientPool{
		dialLocks: make(map[string]*sync.Mutex),
		clients:   make(map[string]*ssh.Client),
	}
}

// defaultKeepaliveProbeTimeout bounds the liveness probe so an unresponsive (but not
// closed) SSH connection cannot stall GetClient indefinitely. It is passed explicitly to
// aliveProbe rather than read from a shared mutable global, so concurrent probes never
// race with test reconfiguration.
const defaultKeepaliveProbeTimeout = 5 * time.Second

// keepAliver is the subset of *ssh.Client aliveProbe uses; extracted so the probe's
// goroutine behaviour can be unit-tested with a faked (hung or dead) connection.
type keepAliver interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
}

// aliveProbe reports whether an existing client answers a keepalive request within the
// probe timeout. A blocked or dead connection reports false so it can be evicted.
func aliveProbe(c keepAliver, timeout time.Duration) bool {
	if c == nil {
		return false
	}
	// Buffered (cap 1) so the losing goroutine can always send and exit even after
	// the other case wins the select; an unbuffered channel leaves it blocked forever.
	done := make(chan bool, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- err == nil
	}()
	timedOut := make(chan bool, 1)
	go func() {
		time.Sleep(timeout)
		timedOut <- true
	}()
	select {
	case ok := <-done:
		return ok
	case <-timedOut:
		return false
	}
}

// GetClient returns an active *ssh.Client for the given session, dialing a new one if none
// exists or if the pooled one is stale. A per-key dial lock prevents concurrent misses on the
// same session from dialing duplicate connections.
func (p *ClientPool) GetClient(sess *model.Session) (*ssh.Client, error) {
	if sess == nil {
		return nil, fmt.Errorf("session is nil")
	}
	key := sess.DeterministicID()

	p.mu.Lock()
	lk, exists := p.dialLocks[key]
	if !exists {
		lk = new(sync.Mutex)
		p.dialLocks[key] = lk
	}
	existing := p.clients[key]
	p.mu.Unlock()

	lk.Lock()
	defer lk.Unlock()

	p.mu.Lock()
	existing = p.clients[key]
	p.mu.Unlock()

	if existing != nil && aliveProbe(existing, defaultKeepaliveProbeTimeout) {
		return existing, nil
	}
	if existing != nil {
		p.mu.Lock()
		if p.clients[key] == existing {
			delete(p.clients, key)
		}
		p.mu.Unlock()
		_ = existing.Close()
	}

	client, err := DialClient(sess)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	if old, exists := p.clients[key]; exists && old != nil {
		_ = old.Close()
	}
	p.dials++
	p.clients[key] = client
	p.mu.Unlock()
	return client, nil
}

// DialCount reports how many SSH connections the pool has dialed (instrumented).
func (p *ClientPool) DialCount() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dials
}

// CloseAll closes all pooled SSH connections.
func (p *ClientPool) CloseAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, c := range p.clients {
		if c != nil {
			_ = c.Close()
		}
		delete(p.clients, k)
	}
}

// EvictHost closes any pooled SSH connections matching host (and port if > 0) so the next
// connection re-runs the SSH handshake and host key check.
func (p *ClientPool) EvictHost(host string, port int) {
	host = strings.ToLower(strings.TrimSpace(host))
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, c := range p.clients {
		if c == nil {
			delete(p.clients, k)
			continue
		}
		h, pStr, err := net.SplitHostPort(c.RemoteAddr().String())
		if err != nil || !strings.EqualFold(h, host) {
			continue
		}
		if port > 0 && pStr != fmt.Sprintf("%d", port) {
			continue
		}
		_ = c.Close()
		delete(p.clients, k)
	}
}
