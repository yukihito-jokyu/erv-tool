//go:build !unix

package process

import "os"

// Alive は、プロセス番号 pid のプロセスがいるかを返す。
// unix 以外では合図 0 で確かめられないので、プロセスを開けるかで見る（Windows では、いないプロセスは開けない）。
func Alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	_ = p.Release() //nolint:errcheck // 開けたかだけを見るので、手放すときの誤りは使わない

	return true
}
