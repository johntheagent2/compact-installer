package installer

import (
	"os"
	"path/filepath"
)

// parentOf returns the parent folder, or "" at a root.
func parentOf(p string) string {
	d := filepath.Dir(p)
	if d == p || d == "." {
		return ""
	}
	return d
}

// statPath reports whether the path exists (err == nil) and whether it is a folder.
func statPath(p string) (isDir bool, err error) {
	st, err := os.Stat(p)
	if err != nil {
		return false, err
	}
	return st.IsDir(), nil
}
