package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	mysql "mcp-gp-mysql/internal"
)

// profileClients belongs to the serial stdio dispatcher. There is no active
// profile: each database call resolves its own explicit profile argument.
type profileClients struct {
	profiles map[string]map[string]string
	clients  map[string]*mysql.Client
	legacy   bool
}

// installationRoot is independent of the MCP client's working directory.
func installationRoot() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate MCP executable: %w", err)
	}
	root := filepath.Dir(executable)
	if name := filepath.Base(root); strings.EqualFold(name, "dist") || strings.EqualFold(name, "bin") {
		root = filepath.Dir(root)
	}
	return root, nil
}

func discoverProfiles() (string, error) {
	root, err := installationRoot()
	if err != nil {
		return "", err
	}
	fallback := os.Getenv("MYSQL_PROFILES_FILE")
	explicit := fallback != ""
	if !explicit {
		if appData := os.Getenv("APPDATA"); appData != "" {
			fallback = filepath.Join(appData, "Claude", "mysql-profiles.json")
		}
	}
	return findProfiles(root, fallback, explicit)
}

func findProfiles(root, fallback string, explicit bool) (string, error) {
	local := filepath.Join(root, "mysql-profiles.json")
	for _, path := range []string{local, fallback} {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err == nil {
			if info.IsDir() {
				return "", fmt.Errorf("profiles path is a directory: %s", path)
			}
			return path, nil
		}
		if !os.IsNotExist(err) || (path == fallback && explicit) {
			return "", fmt.Errorf("locate profiles: %w", err)
		}
	}
	return "", nil // No file configured or discovered: legacy environment mode.
}

func loadProfiles(path string) (*profileClients, error) {
	p := &profileClients{clients: make(map[string]*mysql.Client)}
	if path == "" {
		p.legacy = true
		p.clients["default"] = mysql.NewClient()
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read profiles: %w", err)
	}
	var config struct {
		Profiles map[string]map[string]string `json:"profiles"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("invalid profiles JSON: %w", err)
	}
	if len(config.Profiles) == 0 {
		return nil, fmt.Errorf("profiles must not be empty")
	}
	for name, env := range config.Profiles {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("profile names must not be empty")
		}
		for _, key := range []string{"MYSQL_PASSWORD", "SAFETY_KEY"} {
			ref, exists := env[key+"_ENV"]
			if !exists {
				continue
			}
			if !validEnvName(ref) {
				return nil, fmt.Errorf("profile %q has an invalid %s_ENV variable name", name, key)
			}
			if _, literal := env[key]; literal {
				return nil, fmt.Errorf("profile %q must use either %s or %s_ENV, not both", name, key, key)
			}
			value, found := os.LookupEnv(ref)
			if !found {
				return nil, fmt.Errorf("profile %q requires environment variable %s", name, ref)
			}
			env[key] = value
			delete(env, key+"_ENV")
		}
		for _, key := range []string{"MYSQL_HOST", "MYSQL_USER", "MYSQL_DATABASE"} {
			if strings.TrimSpace(env[key]) == "" {
				return nil, fmt.Errorf("profile %q requires %s", name, key)
			}
		}
	}
	p.profiles = config.Profiles
	return p, nil
}

func (p *profileClients) names() []string {
	if p.legacy {
		return []string{"default"}
	}
	names := make([]string, 0, len(p.profiles))
	for name := range p.profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (p *profileClients) resolve(args map[string]interface{}) (*mysql.Client, error) {
	name, provided := args["profile"]
	if !provided && p.legacy {
		return p.clients["default"], nil
	}
	selected, ok := name.(string)
	if !ok || selected == "" {
		return nil, fmt.Errorf("profile is required and must be a non-empty string; use profiles to list names")
	}
	if p.legacy {
		if selected == "default" {
			return p.clients["default"], nil
		}
		return nil, fmt.Errorf("unknown profile %q", selected)
	}
	env, ok := p.profiles[selected]
	if !ok {
		return nil, fmt.Errorf("unknown profile %q", selected)
	}
	if client := p.clients[selected]; client != nil {
		return client, nil
	}
	// No fallback to process credentials or policy: profiles are isolated.
	client := mysql.NewClientWithEnv(func(key string) string { return env[key] })
	p.clients[selected] = client
	return client, nil
}

func (p *profileClients) call(tool string, args map[string]interface{}) (toolResult, error) {
	if tool == "profiles" {
		data, err := json.Marshal(p.names())
		if err != nil {
			return toolResult{}, err
		}
		return toolResult{Text: string(data), Data: p.names()}, nil
	}
	client, err := p.resolve(args)
	if err != nil {
		return toolResult{}, err
	}
	return callClientMethod(client, tool, args)
}

func (p *profileClients) tools() []ToolDefinition {
	tools := getToolsList()
	for i := range tools {
		schema := tools[i].InputSchema
		schema["properties"].(map[string]interface{})["profile"] = map[string]interface{}{
			"type": "string", "enum": p.names(), "description": "Connection profile for this call. Use profiles to list available names.",
		}
		if !p.legacy {
			required, _ := schema["required"].([]string)
			schema["required"] = append(required, "profile")
		}
	}
	return append(tools, ToolDefinition{
		Name: "profiles", Title: "List Connection Profiles",
		Description: "List configured connection profile names without credentials. Does not connect to any database. Pass profile explicitly to each database tool; there is no globally active profile.",
		InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
	})
}

func (p *profileClients) close() {
	for _, client := range p.clients {
		_ = client.Close()
	}
}
