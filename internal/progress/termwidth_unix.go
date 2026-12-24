//go:build linux || darwin || freebsd || openbsd || netbsd

package progress

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

type termWinsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func terminalWidth(out any) int {
	if f, ok := out.(*os.File); ok {
		var ws termWinsize
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws))); errno == 0 && ws.Col > 0 {
			return int(ws.Col)
		}
	}
	if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols > 0 {
		return cols
	}
	return 100
}
