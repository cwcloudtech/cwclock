//go:build !unix && !windows

// js/wasm (the Web CLI build), plan9, wasip1… have no process-group control:
// a plain, empty SysProcAttr keeps helm install compiling everywhere.
package handlers

import "syscall"

func helmInstallSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{}
}
