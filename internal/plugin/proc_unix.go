//go:build linux || darwin

package plugin

import (
	"os"
	"syscall"
)

// processJob 在 unix 上用进程组实现「连同子进程一并回收」：
// pluginSysProcAttr 设置 Setpgid，插件自成组长，子进程继承组 ID，
// close 时 Kill(-pgid) 整组强杀——等价于 Windows Job Object 的 KILL_ON_JOB_CLOSE。
// 与 Windows 不同，组 ID 在 fork 时即继承，不存在 Start→assign 间隙的子进程逃逸。
type processJob struct {
	pid int
}

func newProcessJob() processJob { return processJob{} }

func (j *processJob) assign(p *os.Process) error {
	if p != nil {
		j.pid = p.Pid
	}
	return nil
}

func (j processJob) close() {
	if j.pid != 0 {
		_ = syscall.Kill(-j.pid, syscall.SIGKILL)
	}
}

func pluginSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// resumeProcess unix 无挂起创建，无需恢复。
func resumeProcess(*os.Process) error { return nil }

func (j processJob) empty() bool { return j.pid == 0 }
