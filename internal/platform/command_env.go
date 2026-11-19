package platform

import "os/exec"

// SetCommandEnv sets a child-only override when a value was configured.
func SetCommandEnv(cmd *exec.Cmd, name, value string) *exec.Cmd {
	if value != "" {
		cmd.Env = append(cmd.Environ(), name+"="+value)
	}
	return cmd
}
