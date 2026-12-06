// Command build creates dist/compact-installer.zip: the exe, apps.json, claude-setup/ and the README.
//
// Usage: go run ./cmd/build [-version v1.2.3]
package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	version := flag.String("version", "dev", "version stamped into the exe (shown by --version)")
	flag.Parse()
	if err := build(*version); err != nil {
		fmt.Fprintln(os.Stderr, "build failed:", err)
		os.Exit(1)
	}
}

func build(version string) error {
	dist := "dist"
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	exe := filepath.Join(dist, "compact-installer.exe")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.version="+version, "-o", exe, "./cmd/compact-installer")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	archive := filepath.Join(dist, "compact-installer.zip")
	out, err := os.Create(archive)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	add := func(path, name string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	}
	for _, f := range [][2]string{{exe, "compact-installer.exe"}, {"apps.json", "apps.json"}, {"README.md", "README.md"}} {
		if err := add(f[0], f[1]); err != nil {
			return err
		}
	}
	err = filepath.WalkDir("claude-setup", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return add(p, strings.ReplaceAll(p, `\`, "/"))
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	fmt.Println("Created " + archive)
	return nil
}
