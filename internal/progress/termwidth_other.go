//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd

package progress

import (
	"os"
	"strconv"
)

func terminalWidth(_ any) int {
	if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols > 0 {
		return cols
	}
	return 100
}
