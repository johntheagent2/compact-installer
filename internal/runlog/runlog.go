// Package runlog writes the per-run UTF-8 log and echoes messages to the screen.
package runlog

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Log is one run's log file.
type Log struct {
	Path string
	f    *os.File
	out  io.Writer
	now  func() time.Time
}

// New creates logs/install-<timestamp>-<8 hex>.log under root.
func New(root string, now func() time.Time, out io.Writer) (*Log, error) {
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
	l := &Log{Path: path, f: f, out: out, now: now}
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

// Message writes the line to the log and the screen.
func (l *Log) Message(msg string) {
	l.LogOnly(msg)
	fmt.Fprintln(l.out, msg)
}

// Print writes already styled text to the screen only.
func (l *Log) Print(styled string) { fmt.Fprintln(l.out, styled) }

// Divert sends screen output to w until the returned function is called. The log file is
// unaffected.
func (l *Log) Divert(w io.Writer) (restore func()) {
	prev := l.out
	l.out = w
	return func() { l.out = prev }
}

// Out is the screen writer.
func (l *Log) Out() io.Writer { return l.out }
