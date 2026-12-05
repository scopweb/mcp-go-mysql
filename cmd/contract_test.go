package main

// Tests for the common contract: the envelope of 13 fields that every tool
// response publishes in structuredContent.

import (
	"encoding/json"
	"testing"
)

// contractFields are the 13 fields of the common envelope. The names are part
// of the contract: the orchestrator reads them by name.
var contractFields = []string{
	"success", "summary", "command", "path", "exitCode", "durationMs",
	"timedOut", "truncated", "stdout", "stderr", "data", "errors", "requestId",
}

// callTool performs a tools/call and returns the tool response.
func callTool(t *testing.T, p *profileClients, name string, args map[string]interface{}) ToolResponse {
	t.Helper()
	msg := &MCPMessage{
		JSONRpc: JSONRPCVer,
		ID:      1,
		Method:  "tools/call",
		Params:  map[string]interface{}{"name": name, "arguments": args},
	}
	response := handleMessage(p, msg)
	if response == nil {
		t.Fatal("expected a response")
	}
	result, ok := response.Result.(ToolResponse)
	if !ok {
		t.Fatalf("unexpected result type: %T", response.Result)
	}
	return result
}

// envelopeFromResult returns the envelope published in structuredContent.
func envelopeFromResult(t *testing.T, result ToolResponse) Envelope {
	t.Helper()
	env, ok := result.StructuredContent.(Envelope)
	if !ok {
		t.Fatalf("structuredContent deberia ser el sobre, obtuve %T", result.StructuredContent)
	}
	return env
}

// TestEveryToolResponseCarriesTheEnvelope checks the dispatcher: no tool can
// forget the contract.
func TestEveryToolResponseCarriesTheEnvelope(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"comercial":{"MYSQL_HOST":"localhost","MYSQL_USER":"u","MYSQL_PASSWORD":"s","MYSQL_DATABASE":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	result := callTool(t, p, "profiles", nil)
	if result.IsError {
		t.Fatal("the profiles tool must not fail")
	}

	env := envelopeFromResult(t, result)
	if !env.Success {
		t.Errorf("la operacion fue correcta: %+v", env)
	}
	if env.Summary == "" {
		t.Error("el summary no puede ir vacio")
	}
	if env.Command != "profiles" {
		t.Errorf("command inesperado: %q", env.Command)
	}
	if env.RequestID == "" {
		t.Error("el requestId no puede ir vacio")
	}
	if len(env.Errors) != 0 {
		t.Errorf("una operacion correcta no lleva errores: %+v", env.Errors)
	}
}

// TestTheEnvelopeCarriesTheThirteenFields checks the shape of the envelope.
func TestTheEnvelopeCarriesTheThirteenFields(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"comercial":{"MYSQL_HOST":"localhost","MYSQL_USER":"u","MYSQL_PASSWORD":"s","MYSQL_DATABASE":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	result := callTool(t, p, "profiles", nil)
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, field := range contractFields {
		if _, ok := fields[field]; !ok {
			t.Errorf("falta el campo %q en el sobre", field)
		}
	}
}

// TestAFailureCarriesACodedError checks that a failure is explicable.
func TestAFailureCarriesACodedError(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"comercial":{"MYSQL_HOST":"localhost","MYSQL_USER":"u","MYSQL_PASSWORD":"s","MYSQL_DATABASE":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	// No profile argument: the call must fail with an explanation.
	result := callTool(t, p, "query", map[string]interface{}{"sql": "SELECT 1"})
	if !result.IsError {
		t.Fatal("se esperaba un error")
	}

	env := envelopeFromResult(t, result)
	if env.Success {
		t.Error("un error no puede ser success")
	}
	if len(env.Errors) != 1 {
		t.Fatalf("un fallo sin errores no es explicable: %+v", env.Errors)
	}
	if env.Errors[0].Code != codeInvalidArguments {
		t.Errorf("codigo inesperado: %q", env.Errors[0].Code)
	}
	if env.Errors[0].Message == "" {
		t.Error("el error necesita un mensaje")
	}
	if env.Stderr == "" {
		t.Error("un fallo debe llevar su salida en stderr")
	}
}

// TestTheTextDoesNotChange checks the compatibility: the text the client has
// always read is still there.
func TestTheTextDoesNotChange(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"comercial":{"MYSQL_HOST":"localhost","MYSQL_USER":"u","MYSQL_PASSWORD":"s","MYSQL_DATABASE":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	result := callTool(t, p, "profiles", nil)
	if len(result.Content) == 0 {
		t.Fatal("la respuesta no lleva contenido")
	}
	if result.Content[0].Text != `["comercial"]` {
		t.Errorf("el texto debe quedarse igual: %q", result.Content[0].Text)
	}
}

// TestTheNativePayloadTravelsInsideData checks that the structured answer
// reaches the client, not only the prose.
func TestTheNativePayloadTravelsInsideData(t *testing.T) {
	p, err := testProfiles(t, `{"profiles":{"comercial":{"MYSQL_HOST":"localhost","MYSQL_USER":"u","MYSQL_PASSWORD":"s","MYSQL_DATABASE":"d"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	result := callTool(t, p, "profiles", nil)
	env := envelopeFromResult(t, result)
	names, ok := env.Data.([]string)
	if !ok {
		t.Fatalf("data deberia traer los nombres de perfil, obtuve %T", env.Data)
	}
	if len(names) != 1 || names[0] != "comercial" {
		t.Errorf("payload inesperado: %v", names)
	}
}

// TestSealResolvesSuccessWithErrors checks the invariants.
func TestSealResolvesSuccessWithErrors(t *testing.T) {
	env := Envelope{
		Success: true,
		Summary: "ok",
		Errors:  []EnvelopeErr{{Code: "x", Message: "y"}},
	}.seal()
	if env.Success {
		t.Error("success=true con errors es un estado imposible")
	}
}

// TestTheFailureCodeIsStable checks the classification of the failures.
func TestTheFailureCodeIsStable(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"only SELECT, WITH (CTE), and SHOW queries are allowed. Use 'execute' for modifications", codeReadOnly},
		{"access to table 'secrets' is not allowed", codeTableNotAllowed},
		{"operation affects 900 rows (>500). Provide safety key to confirm. Changes have been rolled back", codeConfirmation},
		{"security validation failed: statement \"DROP\" is not allowed (privilege management or filesystem access)", codeSecurity},
		{"profile is required and must be a non-empty string; use profiles to list names", codeInvalidArguments},
		{"Error 1146 (42S02): Table 'db.t' doesn't exist", codeDatabase},
		{"algo raro", codeToolError},
	}
	for _, tc := range cases {
		if got := failureCode(tc.text); got != tc.want {
			t.Errorf("failureCode(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}
