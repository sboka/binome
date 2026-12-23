package mcp

import (
	"context"
	"strings"
	"testing"

	"binome/internal/model"
)

func TestMCPToolAliasTolerance(t *testing.T) {
	srv, store := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	args := map[string]interface{}{"host_or_id": "rpi-gateway", "command": "rm -rf /"}
	res, err := srv.InvokeToolWithContext(context.Background(), "stdio", "binome-remote_ssh_exec", args)
	if err == nil || !strings.Contains(err.Error(), "guardrail blocked") {
		t.Errorf("aliased tool name should still dispatch ssh_exec and get blocked: %v", err)
	}
	_ = res

	logs, lerr := store.GetAuditLogs(1)
	if lerr == nil && len(logs) > 0 {
		if logs[0].ToolName != "binome-remote_ssh_exec" {
			t.Errorf("audit should record the original alias name, got %q", logs[0].ToolName)
		}
		if logs[0].Status != "blocked" {
			t.Errorf("aliased ssh_exec audit status should be blocked, got %q", logs[0].Status)
		}
	}
}

// TestMCPAliasedToolRespectsTokenScope guards the scope-canonicalization fix: an exec-scoped
// API token calling the server-prefixed alias must be authorized (scope checked on the
// canonical name) and reach dispatch, instead of being denied with the admin-only default scope.
func TestMCPAliasedToolRespectsTokenScope(t *testing.T) {
	srv, _ := setupTestMCPServer(t, Guardrails{BlockDangerous: true})

	tok := &model.APIToken{Name: "exec-only", Permissions: []string{model.ScopeSSHExec}}
	ctx := model.WithPrincipal(context.Background(), &model.Principal{
		Kind:  model.PrincipalToken,
		Name:  tok.Name,
		Token: tok,
	})

	args := map[string]interface{}{"host_or_id": "rpi-gateway", "command": "rm -rf /"}
	_, err := srv.InvokeToolWithContext(ctx, "http", "binome-remote_ssh_exec", args)
	if err == nil {
		t.Fatal("expected guardrail block, got nil error")
	}
	if strings.Contains(err.Error(), "lacks required scope") {
		t.Errorf("ssh:exec token should be authorized for aliased ssh_exec, got scope denial: %v", err)
	}
	if !strings.Contains(err.Error(), "guardrail blocked") {
		t.Errorf("aliased ssh_exec should dispatch and hit the guardrail, got: %v", err)
	}
}
