package mcp

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"

	"binome/internal/model"
	"golang.org/x/crypto/ssh"
)

func TestShqEscaping(t *testing.T) {
	cases := []struct {
		in  string
		out string
	}{
		{"plain", "plain"},
		{"it's", "it'\\''s"},
		{"f['path']", "f['\\''path'\\'']"},
		{"a\\b", "a\\b"},
		{"'", "'\\''"},
		{"''", "'\\'''\\''"},
	}
	for _, c := range cases {
		got := shq(c.in)
		if got != c.out {
			t.Errorf("shq(%q): expected %q, got %q", c.in, c.out, got)
		}
	}
}

func TestBuildLaunchCommandQuoting(t *testing.T) {
	t.Setenv(asyncTaskDirEnv, "")
	t.Setenv(asyncShmMinMBEnv, "")

	sessSlug := "sess"
	taskID := "2b4fd2e4-4d2f-42f2-9a3d-0d0f9e2f1a2b"
	command := "python3 -c \"print(f['path'])\"; echo 'done'"
	innerFull := command + `; echo $? > "$_BINOME_B.rc"`

	launch := buildLaunchCommand(sessSlug, taskID, command, innerFull)

	if !strings.Contains(launch, `printf %s '`+shq(command)+`' > "$B.cmd"`) {
		t.Fatalf("launch missing correctly-escaped .cmd segment: %s", launch)
	}
	if !strings.Contains(launch, `nohup sh -c '`+shq(innerFull)+`' > "$B.out"`) {
		t.Fatalf("launch missing correctly-escaped sh -c segment: %s", launch)
	}

	printfSeg := between(launch, `; printf %s `, ` > "$B.cmd"`)
	if printfSeg == "" {
		t.Fatalf("printf segment not found: %s", launch)
	}
	if round := posixQuoteRemoval(printfSeg); round != command {
		t.Errorf("printf segment round-trip: expected %q, got %q", command, round)
	}
	shSeg := between(launch, "nohup sh -c ", ` > "$B.out"`)
	if shSeg == "" {
		t.Fatalf("sh -c segment not found: %s", launch)
	}
	if round := posixQuoteRemoval(shSeg); round != innerFull {
		t.Errorf("sh -c segment round-trip: expected %q, got %q", innerFull, round)
	}
}

func TestBuildResolveRootSnippet(t *testing.T) {
	t.Run("default priority order and 32MiB threshold", func(t *testing.T) {
		s := buildResolveRootSnippet("", defaultAsyncShmMinMB)
		shmIdx := strings.Index(s, "/dev/shm/binome-tasks")
		xdgIdx := strings.Index(s, "$XDG_RUNTIME_DIR/binome-tasks")
		tmpIdx := strings.Index(s, "/tmp/binome-tasks")
		if shmIdx < 0 || xdgIdx < 0 || tmpIdx < 0 {
			t.Fatalf("missing expected candidate roots in snippet: %s", s)
		}
		if !(shmIdx < xdgIdx && xdgIdx < tmpIdx) {
			t.Errorf("expected /dev/shm < $XDG_RUNTIME_DIR < /tmp priority order, got %d < %d < %d", shmIdx, xdgIdx, tmpIdx)
		}
		if !strings.Contains(s, "df -Pk /dev/shm") || !strings.Contains(s, "-ge 32768") {
			t.Errorf("expected df -Pk /dev/shm and 32768 KiB threshold in snippet: %s", s)
		}
		if !strings.Contains(s, asyncTaskDirEnv) {
			t.Errorf("expected remote %s check in snippet: %s", asyncTaskDirEnv, s)
		}
	})

	t.Run("custom min shm MB", func(t *testing.T) {
		t.Setenv(asyncShmMinMBEnv, "64")
		if got := asyncShmMinMB(); got != 64 {
			t.Fatalf("expected 64, got %d", got)
		}
		s := buildResolveRootSnippet("", asyncShmMinMB())
		if !strings.Contains(s, "-ge 65536") {
			t.Errorf("expected 65536 KiB threshold, got: %s", s)
		}

		t.Setenv(asyncShmMinMBEnv, "invalid")
		if got := asyncShmMinMB(); got != defaultAsyncShmMinMB {
			t.Errorf("expected default %d for invalid env, got %d", defaultAsyncShmMinMB, got)
		}
		t.Setenv(asyncShmMinMBEnv, "-5")
		if got := asyncShmMinMB(); got != defaultAsyncShmMinMB {
			t.Errorf("expected default %d for negative env, got %d", defaultAsyncShmMinMB, got)
		}
	})

	t.Run("explicit override", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "/mnt/ram/my tasks/")
		if got := asyncTaskDirOverride(); got != "/mnt/ram/my tasks" {
			t.Fatalf("expected trimmed override, got %q", got)
		}
		s := buildResolveRootSnippet(asyncTaskDirOverride(), defaultAsyncShmMinMB)
		if !strings.Contains(s, "R='/mnt/ram/my tasks'") {
			t.Errorf("expected override root assignment, got: %s", s)
		}
		if strings.Contains(s, "df -Pk") {
			t.Errorf("override should bypass df -Pk check: %s", s)
		}
	})
}

func TestBuildLaunchCommandIncludesPruning(t *testing.T) {
	t.Setenv(asyncTaskDirEnv, "")
	launch := buildLaunchCommand("sess-1", "2b4fd2e4-4d2f-42f2-9a3d-0d0f9e2f1a2b", "echo hi", `echo hi; echo $? > "$_BINOME_B.rc"`)
	for _, want := range []string{
		`find "$DIR" -type f -name '*.pid' -mtime +0`,
		`kill -0 "$_op"`,
		`rm -f "$_b.pid" "$_b.out" "$_b.rc" "$_b.cmd"`,
		`|| true`,
	} {
		if !strings.Contains(launch, want) {
			t.Errorf("expected launch command to contain stale-pruning segment %q: %s", want, launch)
		}
	}
}

func TestBuildProbeAndCancelRestartSafe(t *testing.T) {
	sessSlug := "sess-1"
	taskID := "2b4fd2e4-4d2f-42f2-9a3d-0d0f9e2f1a2b"

	t.Run("default candidate roots", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "")
		probe := buildProbeCommand(sessSlug, taskID, 4096)
		cancel := buildCancelCommand(sessSlug, taskID)

		for name, cmd := range map[string]string{"probe": probe, "cancel": cancel} {
			shmIdx := strings.Index(cmd, "/dev/shm/binome-tasks")
			xdgIdx := strings.Index(cmd, "${XDG_RUNTIME_DIR:+$XDG_RUNTIME_DIR/binome-tasks}")
			tmpIdx := strings.Index(cmd, "/tmp/binome-tasks")
			if !(shmIdx > 0 && shmIdx < xdgIdx && xdgIdx < tmpIdx) {
				t.Errorf("%s missing expected root priority order: %s", name, cmd)
			}
			if !strings.Contains(cmd, sessSlug+"/"+taskID+".pid") {
				t.Errorf("%s missing relative pid check: %s", name, cmd)
			}
		}
		if !strings.Contains(probe, "##PATH##") || !strings.Contains(probe, "##RUNNING##") || !strings.Contains(probe, "##FINISHED##") || !strings.Contains(probe, "##NOFILE##") {
			t.Errorf("probe missing expected markers: %s", probe)
		}
		if !strings.Contains(cancel, "CANCELLED") || !strings.Contains(cancel, "NOTRUNNING") || !strings.Contains(cancel, "NOFILE") {
			t.Errorf("cancel missing expected markers: %s", cancel)
		}
	})

	t.Run("override prepended first", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "/custom/async-root")
		probe := buildProbeCommand(sessSlug, taskID, 4096)
		ovIdx := strings.Index(probe, "'/custom/async-root'")
		shmIdx := strings.Index(probe, "/dev/shm/binome-tasks")
		if !(ovIdx > 0 && ovIdx < shmIdx) {
			t.Errorf("expected override before /dev/shm in probe: %s", probe)
		}
	})
}

func TestParseLaunchOutputAndStorage(t *testing.T) {
	defaultBase := "/tmp/binome-tasks/sess-1/2b4fd2e4-4d2f-42f2-9a3d-0d0f9e2f1a2b"

	cases := []struct {
		name        string
		out         string
		wantPID     string
		wantBase    string
		wantStorage string
	}{
		{
			name:        "dev shm ram 3-line",
			out:         "4242\n/dev/shm/binome-tasks/sess-1/id\nram\n",
			wantPID:     "4242",
			wantBase:    "/dev/shm/binome-tasks/sess-1/id",
			wantStorage: "ram",
		},
		{
			name:        "xdg custom path ram 3-line",
			out:         "4242\n/custom/xdg/binome-tasks/sess-1/id\nram\n",
			wantPID:     "4242",
			wantBase:    "/custom/xdg/binome-tasks/sess-1/id",
			wantStorage: "ram",
		},
		{
			name:        "tmp disk fallback 3-line",
			out:         "4242\n/tmp/binome-tasks/sess-1/id\ndisk\n",
			wantPID:     "4242",
			wantBase:    "/tmp/binome-tasks/sess-1/id",
			wantStorage: "disk",
		},
		{
			name:        "2-line dev shm without storage line",
			out:         "4242\n/dev/shm/binome-tasks/sess-1/id\n",
			wantPID:     "4242",
			wantBase:    "/dev/shm/binome-tasks/sess-1/id",
			wantStorage: "ram",
		},
		{
			name:        "2-line run user without storage line",
			out:         "4242\r\n/run/user/1000/binome-tasks/sess-1/id\r\n",
			wantPID:     "4242",
			wantBase:    "/run/user/1000/binome-tasks/sess-1/id",
			wantStorage: "ram",
		},
		{
			name:        "legacy 1-line pid only",
			out:         "4242\n",
			wantPID:     "4242",
			wantBase:    defaultBase,
			wantStorage: "disk",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pid, base, storage := parseLaunchOutput(tc.out, defaultBase)
			if pid != tc.wantPID || base != tc.wantBase || storage != tc.wantStorage {
				t.Errorf("parseLaunchOutput(%q) = (%q, %q, %q), want (%q, %q, %q)",
					tc.out, pid, base, storage, tc.wantPID, tc.wantBase, tc.wantStorage)
			}
		})
	}
}

func startCustomMockSSHServer(t *testing.T, handler func(cmd string) string) (int, func()) {
	t.Helper()
	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatalf("failed to create signer: %v", err)
	}
	sshCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) != "" {
				return nil, nil
			}
			return nil, fmt.Errorf("unauthorized")
		},
	}
	sshCfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}

	go func() {
		for {
			tcpConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, sshCfg)
				if err != nil {
					return
				}
				go func() {
					for req := range reqs {
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
					}
				}()
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel")
						continue
					}
					ch, requests, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for req := range in {
							if req.Type == "exec" {
								var payload struct {
									Cmd string
								}
								_ = ssh.Unmarshal(req.Payload, &payload)
								_ = req.Reply(true, nil)
								out := handler(payload.Cmd)
								_, _ = ch.Write([]byte(out))
								_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
								_ = ch.Close()
							} else if req.WantReply {
								_ = req.Reply(true, nil)
							}
						}
					}(requests)
				}
			}(tcpConn)
		}
	}()

	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
}

func TestMCPAsyncTaskRAMFirstAndRestartSafe(t *testing.T) {
	var mu sync.Mutex
	var cmds []string
	var mode string
	var lastTaskBase string

	port, cleanup := startCustomMockSSHServer(t, func(cmd string) string {
		mu.Lock()
		defer mu.Unlock()
		cmds = append(cmds, cmd)
		switch {
		case strings.Contains(cmd, "nohup sh -c"):
			taskID := between(cmd, `B="$DIR/`, `";`)
			switch mode {
			case "shm":
				lastTaskBase = "/dev/shm/binome-tasks/ram-sess/" + taskID
				return fmt.Sprintf("5150\n%s\nram\n", lastTaskBase)
			case "xdg":
				lastTaskBase = "/run/user/1000/binome-tasks/ram-sess/" + taskID
				return fmt.Sprintf("5151\n%s\nram\n", lastTaskBase)
			case "disk":
				lastTaskBase = "/tmp/binome-tasks/ram-sess/" + taskID
				return fmt.Sprintf("5152\n%s\ndisk\n", lastTaskBase)
			case "override":
				lastTaskBase = "/var/cache/binome-tasks/ram-sess/" + taskID
				return fmt.Sprintf("5153\n%s\n\n", lastTaskBase)
			default:
				return "5154\n"
			}
		case strings.Contains(cmd, "##RUNNING##"):
			return fmt.Sprintf("##PATH##%s\n##RUNNING##\nprogress line\n", lastTaskBase)
		case strings.Contains(cmd, "CANCELLED"):
			return "CANCELLED 5150\n"
		default:
			return ""
		}
	})
	defer cleanup()

	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})
	sess := &model.Session{
		ID:       "ram-sess",
		Name:     "ram-box",
		Folder:   "Testing",
		Protocol: model.ProtocolSSH,
		Host:     "127.0.0.1",
		Port:     port,
		Username: "testuser",
		AuthType: model.AuthTypePassword,
		Password: "testpass",
	}
	if err := store.SaveSession(sess); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}

	t.Run("ram shm launch and restart-safe poll/cancel", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "")
		mu.Lock()
		mode = "shm"
		mu.Unlock()

		res, err := srv.InvokeTool("stdio", "ssh_exec_async", map[string]interface{}{
			"host_or_id": "ram-box",
			"command":    "echo ram-test",
		})
		if err != nil {
			t.Fatalf("ssh_exec_async failed: %v", err)
		}
		m := res.(map[string]interface{})
		taskID := m["task_id"].(string)
		if m["storage"] != "ram" {
			t.Errorf("expected storage=ram, got %v", m["storage"])
		}
		wantOut := "/dev/shm/binome-tasks/ram-sess/" + taskID + ".out"
		if m["output_path"] != wantOut {
			t.Errorf("expected output_path=%q, got %v", wantOut, m["output_path"])
		}

		// Simulate Binome restart: fresh MCP Server backed by the same SQLite store (empty in-memory tasks map).
		restarted := NewServer(store, Guardrails{BlockDangerous: true})
		defer restarted.Close()

		getRes, err := restarted.InvokeTool("stdio", "ssh_get_task", map[string]interface{}{
			"host_or_id": "ram-box",
			"task_id":    taskID,
		})
		if err != nil {
			t.Fatalf("restart-safe ssh_get_task failed: %v", err)
		}
		gm := getRes.(map[string]interface{})
		if gm["output_path"] != wantOut || gm["storage"] != "ram" || gm["running"] != true {
			t.Errorf("unexpected restarted ssh_get_task result: %+v", gm)
		}

		cancelRes, err := restarted.InvokeTool("stdio", "ssh_cancel_task", map[string]interface{}{
			"host_or_id": "ram-box",
			"task_id":    taskID,
		})
		if err != nil {
			t.Fatalf("restart-safe ssh_cancel_task failed: %v", err)
		}
		cm := cancelRes.(map[string]interface{})
		if cm["cancelled"] != true {
			t.Errorf("expected cancelled=true, got %+v", cm)
		}
	})

	t.Run("xdg runtime dir reports ram storage", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "")
		mu.Lock()
		mode = "xdg"
		mu.Unlock()

		res, err := srv.InvokeTool("stdio", "ssh_exec_async", map[string]interface{}{
			"host_or_id": "ram-box",
			"command":    "echo xdg-test",
		})
		if err != nil {
			t.Fatalf("ssh_exec_async failed: %v", err)
		}
		m := res.(map[string]interface{})
		if m["storage"] != "ram" || !strings.HasPrefix(m["output_path"].(string), "/run/user/1000/binome-tasks/") {
			t.Errorf("expected ram storage under XDG_RUNTIME_DIR, got %+v", m)
		}
	})

	t.Run("disk fallback reports disk storage", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "")
		mu.Lock()
		mode = "disk"
		mu.Unlock()

		res, err := srv.InvokeTool("stdio", "ssh_exec_async", map[string]interface{}{
			"host_or_id": "ram-box",
			"command":    "echo disk-test",
		})
		if err != nil {
			t.Fatalf("ssh_exec_async failed: %v", err)
		}
		m := res.(map[string]interface{})
		if m["storage"] != "disk" || !strings.HasPrefix(m["output_path"].(string), "/tmp/binome-tasks/") {
			t.Errorf("expected disk storage under /tmp/binome-tasks, got %+v", m)
		}
	})

	t.Run("env override BINOME_ASYNC_TASK_DIR", func(t *testing.T) {
		t.Setenv(asyncTaskDirEnv, "/var/cache/binome-tasks")
		mu.Lock()
		mode = "override"
		cmds = nil
		mu.Unlock()

		res, err := srv.InvokeTool("stdio", "ssh_exec_async", map[string]interface{}{
			"host_or_id": "ram-box",
			"command":    "echo override-test",
		})
		if err != nil {
			t.Fatalf("ssh_exec_async failed: %v", err)
		}
		m := res.(map[string]interface{})
		if m["storage"] != "disk" || !strings.HasPrefix(m["output_path"].(string), "/var/cache/binome-tasks/") {
			t.Errorf("expected disk storage under override dir, got %+v", m)
		}
		mu.Lock()
		lastCmd := ""
		if len(cmds) > 0 {
			lastCmd = cmds[len(cmds)-1]
		}
		mu.Unlock()
		if !strings.Contains(lastCmd, "R='/var/cache/binome-tasks'") {
			t.Errorf("expected launch command to use BINOME_ASYNC_TASK_DIR override, got: %s", lastCmd)
		}
	})
}

func between(s, startMarker, endMarker string) string {
	i := strings.Index(s, startMarker)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i+len(startMarker):], endMarker)
	if j < 0 {
		return ""
	}
	return s[i+len(startMarker) : i+len(startMarker)+j]
}

func posixQuoteRemoval(s string) string {
	var result strings.Builder
	single := false
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\'' {
			single = !single
			i++
			continue
		}
		if c == '\\' && !single && i+1 < len(s) {
			result.WriteString(s[i+1 : i+2])
			i += 2
			continue
		}
		if c == '"' && !single {
			i++
			continue
		}
		result.WriteString(s[i : i+1])
		i++
	}
	return result.String()
}
