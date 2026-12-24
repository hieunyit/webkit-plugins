package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// sealedMemfd returns an in-memory file holding content, sealed against any change (managed-scripts.md 6.6): the
// interpreter reads exactly the bytes the runner verified, and nothing is written to disk. There is no fallback: a
// kernel without memfd or sealing fails the task.
func sealedMemfd(name string, content []byte) (*os.File, error) {
	const (
		mfdCloexec   = 0x1
		mfdAllowSeal = 0x2
		fAddSeals    = 1033
		fGetSeals    = 1034
		fSealSeal    = 0x1
		fSealShrink  = 0x2
		fSealGrow    = 0x4
		fSealWrite   = 0x8
		allSeals     = fSealSeal | fSealShrink | fSealGrow | fSealWrite
	)
	namePtr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, err
	}
	fd, _, errno := syscall.Syscall(memfdSyscall, uintptr(unsafe.Pointer(namePtr)), mfdCloexec|mfdAllowSeal, 0)
	if errno != 0 {
		return nil, errno
	}
	f := os.NewFile(fd, name)
	if _, err := f.Write(content); err != nil {
		f.Close()
		return nil, err
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, fAddSeals, allSeals); errno != 0 {
		f.Close()
		return nil, errno
	}
	seals, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, fGetSeals, 0)
	if errno != 0 || seals&allSeals != allSeals {
		f.Close()
		return nil, errors.New("the script memfd is not sealed")
	}
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
