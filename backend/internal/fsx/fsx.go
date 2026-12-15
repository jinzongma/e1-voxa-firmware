// Package fsx 放檔案系統小工具。
package fsx

import (
	"os"
	"path/filepath"
)

// WriteFileAtomic 先寫到同目錄的暫存檔並 fsync，再改名蓋過目標檔。
// 中途斷電時，目標檔不是舊內容就是新內容，不會只寫了一半。
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	serr := tmp.Sync()
	cerr := tmp.Close()
	for _, e := range []error{werr, serr, cerr, os.Chmod(name, 0o644)} {
		if e != nil {
			os.Remove(name)
			return e
		}
	}
	return os.Rename(name, path)
}
