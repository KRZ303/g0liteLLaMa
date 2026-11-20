package platform

import "os/exec"

// SetCommandEnv sets a child-only override when a value was configured.
func SetCommandEnv(cmd *exec.Cmd, name, value string) *exec.Cmd {
	if value != "" {
		cmd.Env = append(cmd.Environ(), name+"="+value)
	}
	return cmd
}

// SetCommandEnvironment overlays values only for this child, including empty values.
func SetCommandEnvironment(cmd *exec.Cmd, environment map[string]string) *exec.Cmd {
	if len(environment) > 0 {
		cmd.Env = cmd.Environ()
		for key, value := range environment {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	return cmd
}
