// Package config は、この道具の環境変数を読む。環境変数は、ここでだけ読む。
package config

import "os"

// Environ は、この道具の環境変数を「名前=値」の列で返す。
func Environ() []string {
	return os.Environ()
}
