package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLogDestinationDefaultIsPerUserFolder(t *testing.T) {
	base := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", base)
		t.Setenv("XDG_STATE_HOME", "")
	} else {
		t.Setenv("XDG_STATE_HOME", base)
		t.Setenv("LOCALAPPDATA", "")
	}

	path, toFile := logDestination("")
	if !toFile {
		t.Fatal("default destination must write to a file")
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("default log path must be absolute, got %q", path)
	}
	if filepath.Base(path) != "mysql-mcp.log" {
		t.Fatalf("default log file must be named mysql-mcp.log, got %q", filepath.Base(path))
	}
	if !strings.HasPrefix(path, base) {
		t.Fatalf("default log path %q must live under %q", path, base)
	}
}

func TestLogDestinationDefaultIgnoresWorkingDirectory(t *testing.T) {
	base := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", base)
	} else {
		t.Setenv("XDG_STATE_HOME", base)
	}

	work := t.TempDir()
	t.Chdir(work)

	path, _ := logDestination("")
	if filepath.Dir(path) == work {
		t.Fatalf("default log path %q must not be the working directory", path)
	}
	if _, err := os.Stat(filepath.Join(work, "mysql-mcp.log")); err == nil {
		t.Fatal("default logging must not create a log file in the working directory")
	}
}

func TestLogDestinationExplicitPathIsUsedAsGiven(t *testing.T) {
	explicit := filepath.Join(t.TempDir(), "logs", "mysql-mcp.log")
	path, toFile := logDestination(explicit)
	if !toFile {
		t.Fatal("an explicit path must write to a file")
	}
	if path != explicit {
		t.Fatalf("expected %q, got %q", explicit, path)
	}

	relative, _ := logDestination("mysql-mcp.log")
	if relative != "mysql-mcp.log" {
		t.Fatalf("a relative path must be kept relative, got %q", relative)
	}
}

func TestLogDestinationCanDisableFileLogging(t *testing.T) {
	for _, value := range []string{"off", "OFF", " none ", "stderr", "-"} {
		path, toFile := logDestination(value)
		if toFile {
			t.Fatalf("LOG_PATH=%q must disable file logging", value)
		}
		if path != "" {
			t.Fatalf("LOG_PATH=%q must not resolve to a path, got %q", value, path)
		}
	}
}

func TestRotateLogFileMovesOversizedLogAside(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "mysql-mcp.log")

	if err := os.WriteFile(logPath, []byte("small"), 0600); err != nil {
		t.Fatalf("write log: %v", err)
	}
	if err := rotateLogFile(logPath); err != nil {
		t.Fatalf("rotate small log: %v", err)
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("small log must be kept in place: %v", err)
	}
	if _, err := os.Stat(logPath + ".1"); err == nil {
		t.Fatal("small log must not be rotated")
	}

	previous := maxLogBytes
	maxLogBytes = 8
	defer func() { maxLogBytes = previous }()

	if err := os.WriteFile(logPath, []byte("0123456789"), 0600); err != nil {
		t.Fatalf("write log: %v", err)
	}
	if err := rotateLogFile(logPath); err != nil {
		t.Fatalf("rotate big log: %v", err)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("oversized log must be moved aside")
	}
	backup, err := os.ReadFile(logPath + ".1")
	if err != nil {
		t.Fatalf("backup log missing: %v", err)
	}
	if string(backup) != "0123456789" {
		t.Fatalf("unexpected backup content %q", backup)
	}
}

func TestRotateLogFileIgnoresMissingFile(t *testing.T) {
	if err := rotateLogFile(filepath.Join(t.TempDir(), "absent.log")); !os.IsNotExist(err) {
		t.Fatalf("expected a not-exist error, got %v", err)
	}
}
