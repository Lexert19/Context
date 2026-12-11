package source

import (
	"io/fs"
	"path/filepath"
	"strings"
)

type DirSource struct {
	root       string
	extensions []string
}

func NewDirSource(root string, exts []string) *DirSource {
	return &DirSource{root: root, extensions: exts}
}

func (d *DirSource) Header() string { return "" }

func (d *DirSource) Collect() ([]string, error) {
	var files []string
	err := filepath.WalkDir(d.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if path != d.root && shouldSkipDir(path, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if MatchExtension(entry.Name(), d.extensions) {
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	return files, err
}

func shouldSkipDir(path, name string) bool {
	switch name {
	case ".git", ".idea", "node_modules":
		return true
	case "target", "build", "dist":
		slash := filepath.ToSlash(path)
		return !strings.Contains(slash, "/src/") && !strings.HasPrefix(slash, "src/")
	}
	return false
}
