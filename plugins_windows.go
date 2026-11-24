//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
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
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func (j processJob) empty() bool { return j.h == 0 }
