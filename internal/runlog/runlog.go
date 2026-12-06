// Package runlog writes the per-run UTF-8 log. Screen output is written separately.
package runlog

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Log is one run's log file.
type Log struct {
	Path string
	f    *os.File
	now  func() time.Time
}

// New creates logs/install-<timestamp>-<8 hex>.log under root.
func New(root string, now func() time.Time) (*Log, error) {
	dir := filepath.Join(root, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	t := now()
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("install-%s-%03d-%s.log", t.Format("20060102-150405"), t.Nanosecond()/1e6, hex.EncodeToString(suffix))
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	l := &Log{Path: path, f: f, now: now}
	if _, err := f.WriteString("Compact Installer\r\n"); err != nil {
		f.Close()
		return nil, err
	}
	return l, nil
}

// Close closes the file.
func (l *Log) Close() { l.f.Close() }

// LogOnly writes a timestamped line to the log only.
func (l *Log) LogOnly(msg string) {
	fmt.Fprintf(l.f, "[%s] %s\r\n", l.now().Format("2006-01-02 15:04:05"), msg)
}
