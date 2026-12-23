package mcp

import (
	"fmt"
	"regexp"
	"strings"
)

// Guardrails configures safety policies for AI agent SSH and SFTP operations.
type Guardrails struct {
	BlockDangerous   bool
	ReadOnly         bool
	MaxTransferBytes int64 // Optional maximum transfer size in bytes (0 = unlimited for streaming)
}

type dangerousPattern struct {
	name  string
	regex *regexp.Regexp
}

var defaultDangerousPatterns = []dangerousPattern{
	{
		name:  "recursive root deletion (rm -rf /)",
		regex: regexp.MustCompile(`(?i)\brm\s+(-[a-zA-Z]*[rf][a-zA-Z]*\s+|--no-preserve-root\s+)*(/|/\*)\s*($|[;&|])`),
	},
	{
		name:  "filesystem format on block device (mkfs)",
		regex: regexp.MustCompile(`(?i)\bmkfs(\.[a-z0-9]+)?\s+.*?/dev/(sd|nvme|mmcblk|vd|hd|xvd)`),
	},
	{
		name:  "raw disk overwrite via dd",
		regex: regexp.MustCompile(`(?i)\bdd\b.*\bof=/dev/(sd|nvme|mmcblk|vd|hd|xvd)`),
	},
	{
		name:  "shell fork bomb",
		regex: regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`),
	},
	{
		name:  "direct redirection onto block device",
		regex: regexp.MustCompile(`>\s*/dev/(sd|nvme|mmcblk|vd|hd|xvd)[a-z0-9]*`),
	},
}

// ValidateCommand checks whether a shell command is permitted under the active guardrails.
func (g Guardrails) ValidateCommand(command string) error {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return fmt.Errorf("command cannot be empty")
	}

	if g.ReadOnly {
		return fmt.Errorf("guardrail blocked: server is running in read-only MCP mode (ssh_exec disabled)")
	}

	if g.BlockDangerous {
		for _, pat := range defaultDangerousPatterns {
			if pat.regex.MatchString(trimmed) {
				return fmt.Errorf("guardrail blocked potentially destructive command: %s", pat.name)
			}
		}
	}

	return nil
}

// ValidateWrite checks whether a mutating file operation is permitted.
func (g Guardrails) ValidateWrite(operation string) error {
	if g.ReadOnly {
		return fmt.Errorf("guardrail blocked: %s is disabled in read-only MCP mode", operation)
	}
	return nil
}

// EffectiveMaxTransferBytes resolves the byte limit for a transfer, respecting both
// the caller-supplied requested limit and the server-wide Guardrails.MaxTransferBytes cap.
func (g Guardrails) EffectiveMaxTransferBytes(requested int64) int64 {
	if g.MaxTransferBytes > 0 {
		if requested <= 0 || requested > g.MaxTransferBytes {
			return g.MaxTransferBytes
		}
		return requested
	}
	if requested > 0 {
		return requested
	}
	return 0
}
