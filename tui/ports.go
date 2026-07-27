package tui

import (
	"context"

	"g0litellama/tui/apidata"
)

type portBusyFunc func(host string, port int) bool
type zombieRunnerFinder func(context.Context) []zombieRunner
type zombieRunnerKiller func(context.Context, zombieRunner) error
type zombieRunner = apidata.RecoveryCandidate
