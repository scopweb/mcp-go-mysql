// Command mysql-mcp is an MCP server for MySQL and MariaDB.
// It speaks JSON-RPC 2.0 on stdin/stdout. Tool errors are returned in the
// result payload, not as protocol errors.
package main

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	// Load environment variables from .env if not already set
	if err := loadEnvFile(); err != nil {
		log.Printf("Error al cargar .env: %v", err)
		return
	}

	// Setup logging and ensure file is closed on exit
	if logFile := setupLogging(); logFile != nil {
		defer logFile.Close()
	}

	log.Printf("=== Starting MCP MySQL Server %s ===", Version)

	// Show configuration
	config := getConfiguration()
	log.Printf("Configuration: %+v", config)

	// Load configuration without connecting: databases are opened on first use.
	profilesPath, err := discoverProfiles()
	if err != nil {
		log.Printf("Error al localizar perfiles: %v", err)
		return
	}
	log.Printf("Archivo de perfiles: %s", profilesPath)
	client, err := loadProfiles(profilesPath)
	if err != nil {
		log.Printf("Error al cargar perfiles: %v", err)
		return
	}
	defer client.close()

	log.Println("Starting message processing...")

	// MCP message processing
	scanner := bufio.NewScanner(os.Stdin)
	// The default 64 KiB token limit truncates large tool calls.
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	encoder := json.NewEncoder(os.Stdout)

	messageCount := 0

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// Ignore empty lines
		if line == "" {
			continue
		}

		messageCount++
		log.Printf("Message #%d: %s", messageCount, line)

		var msg MCPMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			log.Printf("Error parsing JSON: %v", err)
			// Send parse error response
			errorResponse := &MCPMessage{
				JSONRpc: "2.0",
				Error: &MCPError{
					Code:    -32700,
					Message: "Parse error",
					Data:    err.Error(),
				},
			}
			if encErr := encoder.Encode(errorResponse); encErr != nil {
				log.Printf("Error sending error response: %v", encErr)
			}
			continue
		}

		// Ensure JSON-RPC version
		if msg.JSONRpc == "" {
			msg.JSONRpc = "2.0"
		}

		log.Printf("Method: %s, ID: %v", msg.Method, msg.ID)

		response := handleMessage(client, &msg)
		if response != nil {
			log.Printf("Sending response #%d", messageCount)
			if err := encoder.Encode(response); err != nil {
				log.Printf("Error sending response: %v", err)
			} else {
				log.Printf("Response sent OK")
			}
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Scanner error: %v", err)
	}

	log.Println("=== Server terminated ===")
}

// maxLogBytes is the size at which the log file is rotated. One backup is kept.
// It is a variable so tests can lower it.
var maxLogBytes int64 = 10 << 20 // 10 MiB

// defaultLogPath is the log file used when LOG_PATH is not set: a fixed
// per-user folder, never the client's working directory. Otherwise every
// project that launches the server leaves its own mysql-mcp.log behind.
func defaultLogPath() string {
	dir := ""
	switch runtime.GOOS {
	case "windows":
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			dir = filepath.Join(base, "mcp-go-mysql", "logs")
		}
	default:
		if base := os.Getenv("XDG_STATE_HOME"); base != "" {
			dir = filepath.Join(base, "mcp-go-mysql")
		} else if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, ".local", "state", "mcp-go-mysql")
		}
	}
	if dir == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			dir = filepath.Join(cache, "mcp-go-mysql")
		} else {
			dir = filepath.Join(os.TempDir(), "mcp-go-mysql")
		}
	}
	return filepath.Join(dir, "mysql-mcp.log")
}

// logDestination resolves LOG_PATH into the log file to use. An empty value
// means the per-user default; "off" (or "none"/"stderr"/"-") disables file
// logging and sends the log to stderr instead.
func logDestination(logPath string) (string, bool) {
	value := strings.TrimSpace(logPath)
	switch strings.ToLower(value) {
	case "":
		return defaultLogPath(), true
	case "off", "none", "stderr", "-":
		return "", false
	default:
		return value, true
	}
}

// rotateLogFile keeps the log bounded: when it grows past maxLogBytes the
// previous file is moved aside as <name>.1 and a fresh one is started.
func rotateLogFile(logPath string) error {
	info, err := os.Stat(logPath)
	if err != nil {
		return err
	}
	if info.Size() < maxLogBytes {
		return nil
	}
	backup := logPath + ".1"
	_ = os.Remove(backup)
	return os.Rename(logPath, backup)
}

// setupLogging writes to LOG_PATH as given (absolute, or relative to the
// working directory). The operator sets it on the MCP entry, so it is not
// confined. Without LOG_PATH the log goes to the per-user default folder.
func setupLogging() *os.File {
	logPath, toFile := logDestination(os.Getenv("LOG_PATH"))
	if !toFile {
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags | log.Lshortfile)
		log.Println("File logging disabled (LOG_PATH): logging to stderr")
		return nil
	}

	// If the folder cannot be created, OpenFile below reports the error
	_ = os.MkdirAll(filepath.Dir(logPath), 0700)

	if err := rotateLogFile(logPath); err != nil && !os.IsNotExist(err) {
		log.Printf("Could not rotate log file: %v", err)
	}

	// Restrictive permissions: 0600 = rw------- (owner only)
	// On Windows: 0600 is ignored, OS handles ACLs
	fileMode := os.FileMode(0600)

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, fileMode)
	if err != nil {
		log.SetOutput(os.Stderr)
		log.Printf("Could not create log file: %v", err)
		return nil
	}

	log.SetOutput(logFile)
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Printf("Logging started: %s (permissions: %o)", logPath, fileMode)
	return logFile
}

func getConfiguration() map[string]string {
	return map[string]string{
		"MYSQL_HOST":     os.Getenv("MYSQL_HOST"),
		"MYSQL_PORT":     os.Getenv("MYSQL_PORT"),
		"MYSQL_USER":     os.Getenv("MYSQL_USER"),
		"MYSQL_PASSWORD": "***", // No mostrar la contraseña en logs
		"MYSQL_DATABASE": os.Getenv("MYSQL_DATABASE"),
		"LOG_PATH":       os.Getenv("LOG_PATH"),
		"MAX_SAFE_ROWS":  os.Getenv("MAX_SAFE_ROWS"),
	}
}
