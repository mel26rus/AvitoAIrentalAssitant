package filesystem

import (
	"os"
	"path/filepath"
)

// BaseDir возвращает папку исполняемого файла. Конфигурация и относительные
// пути приложения разрешаются относительно этой папки.
func BaseDir(configFile string) string {
	if filepath.IsAbs(configFile) {
		return filepath.Dir(configFile)
	}

	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}
