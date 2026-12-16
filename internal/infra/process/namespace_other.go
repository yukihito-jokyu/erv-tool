//go:build !linux && !darwin

package process

// PIDNamespace は、このプロセスの pid が通じる範囲の印を返す。確かめ方を持たない OS では空を返し、
// erv は残ったものを消さない（生き死にを判断しない）。
func PIDNamespace() string {
	return ""
}
