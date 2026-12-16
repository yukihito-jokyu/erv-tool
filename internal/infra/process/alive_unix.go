//go:build unix

package process

import (
	"errors"
	"syscall"
)

// Alive は、プロセス番号 pid のプロセスがいるかを返す。
// 権限が無くて合図を送れない（EPERM）ときも、プロセスはいる。
func Alive(pid int) bool {
	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}
