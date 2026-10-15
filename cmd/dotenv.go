package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// parseDotEnv supports single-line KEY=value, optional export, quotes and comments.
// Values are literal: no variable interpolation, shell execution or escape expansion.
func parseDotEnv(r io.Reader) (map[string]string, error) {
	values := make(map[string]string)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\uFEFF"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !validEnvName(key) {
			return nil, fmt.Errorf("invalid .env assignment at line %d", lineNumber)
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '\'' || value[0] == '"') {
			quote := value[0]
			end := strings.IndexByte(value[1:], quote)
			if end < 0 {
				return nil, fmt.Errorf("unclosed .env quote at line %d", lineNumber)
			}
			end++
			tail := strings.TrimSpace(value[end+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return nil, fmt.Errorf("unexpected text after .env quote at line %d", lineNumber)
			}
			value = value[1:end]
		} else {
			for i := 0; i < len(value); i++ {
				if value[i] == '#' && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
					value = strings.TrimSpace(value[:i])
					break
				}
			}
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read .env: %w", err)
	}
	return values, nil
}

func validEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		if c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

// loadEnvFile only reads configuration. Existing process variables (even empty)
// take precedence. Repeated calls do not overwrite them or modify any files.
func loadEnvFile() error {
	root, err := installationRoot()
	if err != nil {
		return err
	}
	candidates := []string{filepath.Join(root, ".env")}
	if profileFile := os.Getenv("MYSQL_PROFILES_FILE"); profileFile != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(profileFile), ".env"))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "Claude", ".env"))
	}
	candidates = append(candidates, ".env") // Legacy working-directory fallback.
	return loadFirstEnvFile(candidates)
}

func loadFirstEnvFile(candidates []string) error {
	for _, path := range candidates {
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("open .env: %w", err)
		}
		values, parseErr := parseDotEnv(file)
		closeErr := file.Close()
		if parseErr != nil {
			return parseErr
		}
		if closeErr != nil {
			return closeErr
		}
		for key, value := range values {
			if _, exists := os.LookupEnv(key); !exists {
				if err := os.Setenv(key, value); err != nil {
					return fmt.Errorf("set .env variable %s: %w", key, err)
				}
			}
		}
		return nil
	}
	return nil
}
