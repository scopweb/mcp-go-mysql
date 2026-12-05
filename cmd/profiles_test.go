package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testProfiles(t *testing.T, body string) (*profileClients, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return loadProfiles(path)
}

func TestProfilesRoutingAndDiscovery(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"b":{"MYSQL_HOST":"localhost","MYSQL_USER":"b","MYSQL_PASSWORD":"secret-b","MYSQL_DATABASE":"b"},"a":{"MYSQL_HOST":"localhost","MYSQL_USER":"a","MYSQL_PASSWORD":"secret-a","MYSQL_DATABASE":"a"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	names, err := p.call("profiles", nil)
	if err != nil || names.Text != `["a","b"]` {
		t.Fatalf("discovery: %s, %v", names.Text, err)
	}
	if len(p.clients) != 0 {
		t.Fatal("discovery opened clients")
	}
	for _, args := range []map[string]interface{}{nil, {"profile": ""}, {"profile": 42}, {"profile": "missing"}} {
		if _, err := p.resolve(args); err == nil {
			t.Fatalf("accepted invalid profile: %v", args)
		}
	}
	a, err := p.resolve(map[string]interface{}{"profile": "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.resolve(map[string]interface{}{"profile": "b"})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := p.resolve(map[string]interface{}{"profile": "a"})
	if a == b || a != again {
		t.Fatal("clients are not isolated and reused by profile")
	}
	for _, tool := range p.tools() {
		if tool.Name == "profiles" {
			continue
		}
		required := tool.InputSchema["required"].([]string)
		if required[len(required)-1] != "profile" {
			t.Fatalf("%s missing required profile", tool.Name)
		}
	}
	response := handleToolCall(p, &MCPMessage{ID: 1, Params: map[string]interface{}{"name": "query", "arguments": map[string]interface{}{"sql": "SELECT 1"}}})
	if response.Error != nil || !response.Result.(ToolResponse).IsError {
		t.Fatal("missing profile must be a tool error")
	}
}

func TestProfilesInvalidConfiguration(t *testing.T) {
	for _, body := range []string{`{`, `{}`, `{"profiles":{}}`, `{"profiles":{"a":{}}}`, `{"profiles":{"a":{"MYSQL_HOST":12}}}`} {
		if _, err := testProfiles(t, body); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	if _, err := loadProfiles(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestProfileFileSearchOrder(t *testing.T) {
	root := t.TempDir()
	fallback := filepath.Join(t.TempDir(), "mysql-profiles.json")
	if err := os.WriteFile(fallback, []byte(`{"profiles":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := findProfiles(root, fallback, true)
	if err != nil || path != fallback {
		t.Fatalf("fallback: %q %v", path, err)
	}
	local := filepath.Join(root, "mysql-profiles.json")
	if err := os.WriteFile(local, []byte(`invalid JSON`), 0600); err != nil {
		t.Fatal(err)
	}
	path, err = findProfiles(root, fallback, true)
	if err != nil || path != local {
		t.Fatalf("local priority: %q %v", path, err)
	}
	if _, err := loadProfiles(path); err == nil {
		t.Fatal("invalid local file must fail, not use fallback")
	}
	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, err := findProfiles(t.TempDir(), missing, true); err == nil {
		t.Fatal("explicit missing fallback must fail")
	}
	path, err = findProfiles(t.TempDir(), missing, false)
	if err != nil || path != "" {
		t.Fatalf("legacy fallback: %q %v", path, err)
	}
}
func TestLegacyProfile(t *testing.T) {
	p, err := loadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	a, err := p.resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.resolve(map[string]interface{}{"profile": "default"})
	if err != nil || a != b {
		t.Fatal("legacy default mismatch")
	}
	if !reflect.DeepEqual(p.names(), []string{"default"}) {
		t.Fatal(p.names())
	}
	for _, tool := range p.tools() {
		required, _ := tool.InputSchema["required"].([]string)
		if strings.Contains(strings.Join(required, ","), "profile") {
			t.Fatal("legacy requires profile")
		}
	}
}
