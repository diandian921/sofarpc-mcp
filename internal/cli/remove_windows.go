package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// The uninstall command exits immediately after releasing its install lock.
// Keep the pipe writer alive until process exit, when Windows unmaps the exe.
var uninstallWait io.WriteCloser

func removeInstalledBinary(path string) error {
	const sharingViolation = syscall.Errno(32)
	err := os.Remove(path)
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, sharingViolation) {
		return err
	}
	self, e := os.Executable()
	if e != nil {
		return err
	}
	src, e := os.Stat(self)
	if e != nil {
		return err
	}
	dst, e := os.Lstat(path)
	if e != nil || !dst.Mode().IsRegular() || !os.SameFile(src, dst) {
		return err
	}
	system := os.Getenv("SystemRoot")
	if !filepath.IsAbs(system) {
		return err
	}

	// Detach this instance first. A concurrent reinstall must never be a
	// target of the deferred delete. Only the generated basename enters cmd.
	dir := filepath.Dir(path)
	tmp, e := os.CreateTemp(dir, "sofarpc-uninstall-*.tmp")
	if e != nil {
		return e
	}
	name := tmp.Name()
	if e = tmp.Close(); e == nil {
		e = os.Rename(path, name)
	}
	if e != nil {
		_ = os.Remove(name)
		return e
	}

	command := exec.Command(filepath.Join(system, "System32", "cmd.exe"))
	command.Dir = dir
	base := filepath.Base(name)
	command.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd.exe /d /q /c set /p wait= & for /L %i in (1,1,32) do @if exist " + base + " del /q " + base}
	uninstallWait, e = command.StdinPipe()
	if e == nil {
		e = command.Start()
	}
	if e != nil {
		if uninstallWait != nil {
			_ = uninstallWait.Close()
		}
		if restore := os.Rename(name, path); restore != nil {
			return fmt.Errorf("uninstall: %v, restore: %w", e, restore)
		}
		return e
	}
	return command.Process.Release()
}
