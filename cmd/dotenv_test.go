package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDotEnvSyntax(t *testing.T) {
	input := "\uFEFF# comment\r\nexport ONE = plain=equals#hash\r\nTWO=' $literal # secret \\ path '\nTHREE=\"double quoted\" # comment\nFOUR=value # comment\nEMPTY=\n"
	got, err := parseDotEnv(strings.NewReader(input))
	want := map[string]string{"ONE": "plain=equals#hash", "TWO": " $literal # secret \\ path ", "THREE": "double quoted", "FOUR": "value", "EMPTY": ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected parse result: %v", err)
	}
	for _, input := range []string{"secret-without-assignment", "1BAD=secret", "KEY='secret", "KEY=\"secret\" trailing"} {
		_, err := parseDotEnv(strings.NewReader(input))
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("expected value-free syntax error: %v", err)
		}
	}
}

func TestDotEnvIdempotenceAndPrecedence(t *testing.T) {
	const key = "MCP_TEST_DOTENV_SECRET"
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	first, second := filepath.Join(dir, "root.env"), filepath.Join(dir, "fallback.env")
	original := []byte(key + "='root-secret'\n")
	if err := os.WriteFile(first, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte(key+"=fallback-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := loadFirstEnvFile([]string{first, second}); err != nil {
			t.Fatal(err)
		}
		if os.Getenv(key) != "root-secret" {
			t.Fatal("wrong precedence")
		}
	}
	after, err := os.ReadFile(first)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("configuration changed")
	}
	t.Setenv(key, "process-secret")
	if err := loadFirstEnvFile([]string{first}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(key) != "process-secret" {
		t.Fatal("overwrote process environment")
	}
	t.Setenv(key, "")
	if err := loadFirstEnvFile([]string{first}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(key) != "" {
		t.Fatal("overwrote explicit empty value")
	}
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	if err := loadFirstEnvFile([]string{filepath.Join(dir, "missing"), second}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(key) != "fallback-secret" {
		t.Fatal("fallback not loaded")
	}
}

func TestProfileSecretsBackwardCompatibility(t *testing.T) {
	t.Setenv("MCP_TEST_PASSWORD", "resolved-secret")
	t.Setenv("MCP_TEST_KEY", "resolved-key")
	body := []byte(`{"profiles":{"new":{"MYSQL_HOST":"localhost","MYSQL_USER":"user","MYSQL_DATABASE":"db","MYSQL_PASSWORD_ENV":"MCP_TEST_PASSWORD","SAFETY_KEY_ENV":"MCP_TEST_KEY"},"old":{"MYSQL_HOST":"localhost","MYSQL_USER":"user","MYSQL_DATABASE":"db","MYSQL_PASSWORD":"literal-secret"}}}`)
	path := filepath.Join(t.TempDir(), "mysql-profiles.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		p, err := loadProfiles(path)
		if err != nil {
			t.Fatal(err)
		}
		if p.profiles["new"]["MYSQL_PASSWORD"] != "resolved-secret" || p.profiles["new"]["SAFETY_KEY"] != "resolved-key" || p.profiles["old"]["MYSQL_PASSWORD"] != "literal-secret" {
			t.Fatal("incorrect secret resolution")
		}
		names, err := p.call("profiles", nil)
		if err != nil || strings.Contains(names.Text, "secret") || strings.Contains(names.Text, "resolved-key") {
			t.Fatal("discovery leaked secrets")
		}
		p.close()
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, after) {
		t.Fatal("profiles file changed")
	}
}

func TestProfileSecretErrors(t *testing.T) {
	t.Setenv("MCP_TEST_MISSING", "")
	if err := os.Unsetenv("MCP_TEST_MISSING"); err != nil {
		t.Fatal(err)
	}
	for _, fields := range []string{
		`"MYSQL_PASSWORD_ENV":"MCP_TEST_MISSING"`,
		`"MYSQL_PASSWORD_ENV":""`,
		`"MYSQL_PASSWORD_ENV":"bad-name"`,
		`"MYSQL_PASSWORD_ENV":"MCP_TEST_MISSING","MYSQL_PASSWORD":"literal-secret"`,
	} {
		_, err := testProfiles(t, `{"profiles":{"test":{"MYSQL_HOST":"localhost","MYSQL_USER":"user","MYSQL_DATABASE":"db",`+fields+`}}}`)
		if err == nil || strings.Contains(err.Error(), "literal-secret") {
			t.Fatalf("expected safe error, got %v", err)
		}
	}
}
