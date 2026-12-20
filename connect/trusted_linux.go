package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func trustedPaths(configPath string) bool {
	for _, file := range []string{installedConnect, configPath} {
		for current := file; ; current = filepath.Dir(current) {
			stat, e := os.Lstat(current)
			if os.IsNotExist(e) && current == configPath {
				continue
			}
			if e != nil || stat.Mode()&os.ModeSymlink != 0 || stat.Mode().Perm()&0022 != 0 {
				return false
			}
			info, ok := stat.Sys().(*syscall.Stat_t)
			if !ok || info.Uid != 0 {
				return false
			}
			if current == file && !stat.Mode().IsRegular() || current != file && !stat.IsDir() {
				return false
			}
			if current == "/" {
				break
			}
		}
	}
	return true
}
