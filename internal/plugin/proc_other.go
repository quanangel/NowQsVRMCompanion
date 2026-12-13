//go:build !windows && !linux && !darwin

package plugin

import (
	"os"
	"syscall"
)

type processJob struct{}

func newProcessJob() processJob { return processJob{} }

func (processJob) assign(*os.Process) error { return nil }

func (processJob) close() {}

func pluginSysProcAttr() *syscall.SysProcAttr { return nil }

func resumeProcess(*os.Process) error { return nil }

func (j processJob) empty() bool { return true }
