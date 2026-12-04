package filesystem

import (
	"os"
	"path/filepath"
)

// BaseDir возвращает рабочую директорию, если там найден configFile, иначе папку бинарника.
func BaseDir(configFile string) string {
	if filepath.IsAbs(configFile) {
		return filepath.Dir(configFile)
	}

	if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, configFile)); err == nil {
			return wd
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}
