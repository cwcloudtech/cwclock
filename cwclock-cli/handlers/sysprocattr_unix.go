//go:build unix

package handlers

import "syscall"

func helmInstallSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}
