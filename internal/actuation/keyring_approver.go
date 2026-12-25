package actuation

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// RequestKeyringApproval asks for a human Touch ID / Face ID approval with the installed agent-keyring CLI
// (`agent-keyring lease <loginID> --task <taskID> --reason <reason>`). It returns the lease and a function that
// releases it once the write completes.
func RequestKeyringApproval(ctx context.Context, binary, loginID, taskID, reason string) (string, func(), error) {
	if loginID == "" {
		return "", func() {}, fmt.Errorf("high-impact action requires an agent-keyring login_id in policy")
	}
	if binary == "" {
		binary = "agent-keyring"
	}

	cmd := exec.CommandContext(ctx, binary, "lease", loginID, "--task", taskID, "--reason", reason)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return "", func() {}, fmt.Errorf("agent-keyring approval denied or failed: %s (%w)", detail, err)
		}
		return "", func() {}, fmt.Errorf("agent-keyring approval denied or failed: %w", err)
	}

	leaseID := strings.TrimSpace(stdout.String())
	if leaseID == "" {
		return "", func() {}, fmt.Errorf("agent-keyring returned an empty lease id")
	}

	release := func() {
		releaseCmd := exec.Command(binary, "release", leaseID)
		_ = releaseCmd.Run()
	}
	return leaseID, release, nil
}
