package process

import "syscall"

// PIDNamespace は、このプロセスの pid が通じる範囲の印を返す。macOS には PID 名前空間が無いので、起動ごとに替わる
// kern.bootsessionuuid を使う。読めなければ空を返す（生き死にを判断しない）。
func PIDNamespace() string {
	id, err := syscall.Sysctl("kern.bootsessionuuid")
	if err != nil || id == "" {
		return ""
	}

	return "darwin-" + id
}
