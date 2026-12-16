package process

import (
	"os"
	"strings"
)

// PIDNamespace は、このプロセスの pid が通じる範囲の印を返す。OS の起動ごとに替わる boot_id と、PID 名前空間の番号を並べる。
// 最初の PID 名前空間の番号はどの機械でも同じなので、番号だけでは別の機械と見分けられない。
// 読めなければ空を返す（生き死にを判断しない）。
func PIDNamespace() string {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}

	// 中身は「pid:[4026531836]」の形。
	link, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		return ""
	}

	inode := strings.TrimSuffix(strings.TrimPrefix(link, "pid:["), "]")
	if inode == "" || strings.Trim(inode, "0123456789") != "" {
		return ""
	}

	return "linux-" + strings.TrimSpace(string(boot)) + "-" + inode
}
