//go:build windows

package plugin

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"nowqsvrmcompanion/i18n"
)

// processJob 用 Windows Job Object 保证插件及其子进程一并回收。
type processJob struct {
	h windows.Handle
}

func newProcessJob() processJob {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return processJob{}
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		// 设置失败则 KILL_ON_JOB_CLOSE 不生效：关闭句柄返回空 job，
		// 让 stopLocked 退化为直接 Kill，避免插件进程杀不掉。
		windows.CloseHandle(h)
		return processJob{}
	}
	return processJob{h: h}
}

func (j processJob) assign(p *os.Process) error {
	if j.h == 0 || p == nil {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.AssignProcessToJobObject(j.h, h)
}

func (j processJob) close() {
	if j.h != 0 {
		windows.CloseHandle(j.h)
	}
}

func pluginSysProcAttr() *syscall.SysProcAttr {
	// CREATE_NO_WINDOW | CREATE_SUSPENDED：挂起创建，入 Job Object 后再恢复主线程，
	// 杜绝 Start→assign 间隙插件抢生子进程逃逸 job（见 ensure/resumeProcess）。
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x4}
}

// resumeProcess 恢复挂起创建进程的全部线程。进程以 CREATE_SUSPENDED 启动，
// 加入 Job Object 后调用本函数让其真正运行；失败返回错误由调用方强杀收尸。
func resumeProcess(p *os.Process) error {
	if p == nil {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	resumed := false
	for err := windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID != uint32(p.Pid) {
			continue
		}
		th, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
		if err != nil {
			continue
		}
		_, _ = windows.ResumeThread(th)
		_ = windows.CloseHandle(th)
		resumed = true
	}
	if !resumed {
		return i18n.E("err.resumeThread", p.Pid)
	}
	return nil
}

func (j processJob) empty() bool { return j.h == 0 }
