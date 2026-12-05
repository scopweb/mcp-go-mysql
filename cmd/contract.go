package main

// The common contract: the envelope of 13 fields that every tool returns.
//
// The native payload of the server travels inside data, so nothing that is
// read today stops being read: the envelope is added, not substituted. The
// text of the response does not change either.
//
// Invariants:
//
//  1. success=true  => errors is empty.
//  2. success=false => errors has at least one {code, message}.
//  3. summary is never empty: it is the first line the agent reads.
//  4. stdout/stderr carry the literal output of the tool.
//
// The error codes are stable: the agent decides on the code, not on the
// wording of the message.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Envelope is the common contract object.
type Envelope struct {
	Success    bool          `json:"success"`
	Summary    string        `json:"summary"`
	Command    string        `json:"command"`
	Path       string        `json:"path"`
	ExitCode   int           `json:"exitCode"`
	DurationMs int64         `json:"durationMs"`
	TimedOut   bool          `json:"timedOut"`
	Truncated  bool          `json:"truncated"`
	Stdout     string        `json:"stdout"`
	Stderr     string        `json:"stderr"`
	Data       any           `json:"data"`
	Errors     []EnvelopeErr `json:"errors"`
	RequestID  string        `json:"requestId"`
}

// EnvelopeErr is one coded failure.
type EnvelopeErr struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error codes of the contract.
const (
	codeInvalidArguments = "invalid_arguments"
	codeReadOnly         = "read_only_violation"
	codeSecurity         = "security_violation"
	codeTableNotAllowed  = "table_not_allowed"
	codeConfirmation     = "confirmation_required"
	codeDatabase         = "database_error"
	codeToolError        = "tool_error"
)

// toolResult is the answer of a tool: the text the client reads and the
// structured payload the contract carries.
type toolResult struct {
	// Text is the human readable answer. It is the compatibility content and
	// it does not change.
	Text string
	// Data is the structured payload that travels inside the envelope.
	Data any
}

// seal enforces the invariants of the contract.
//
// A failure without an explanation is not a failure the agent can act on, so
// the error is synthesized when it is missing. And an answer that claims
// success while listing errors is a failure.
func (e Envelope) seal() Envelope {
	if e.Summary == "" {
		if e.Success {
			e.Summary = "ok"
		} else {
			e.Summary = "failed"
		}
	}
	if e.Errors == nil {
		e.Errors = []EnvelopeErr{}
	}
	if !e.Success && len(e.Errors) == 0 {
		message := firstLine(e.Stderr)
		if message == "" {
			message = e.Summary
		}
		e.Errors = []EnvelopeErr{{Code: codeToolError, Message: message}}
	}
	if e.Success && len(e.Errors) > 0 {
		e.Success = false
	}
	for i := range e.Errors {
		if e.Errors[i].Code == "" {
			e.Errors[i].Code = codeToolError
		}
		if e.Errors[i].Message == "" {
			e.Errors[i].Message = "failed without detail"
		}
	}
	return e
}

// envelopeOf builds the envelope of a tool response.
//
// The summary is the first line of the answer: it is what the agent reads
// first, and it is already written for the human.
func envelopeOf(tool string, result toolResult, isError bool) Envelope {
	env := Envelope{
		Success:   !isError,
		Command:   tool,
		Data:      result.Data,
		Errors:    []EnvelopeErr{},
		RequestID: newRequestID(),
	}
	if isError {
		env.Stderr = result.Text
		env.Summary = failureSummary(result.Text)
		env.Errors = []EnvelopeErr{{
			Code:    failureCode(result.Text),
			Message: strings.TrimSpace(result.Text),
		}}
	} else {
		env.Stdout = result.Text
		env.Summary = successSummary(result.Text)
	}
	return env.seal()
}

// successSummary writes the one line summary of a successful answer.
func successSummary(text string) string {
	if line := firstLine(text); line != "" {
		return line
	}
	return "ok"
}

// failureSummary writes the one line summary of a failure.
func failureSummary(text string) string {
	if line := firstLine(text); line != "" {
		return line
	}
	return "failed"
}

// failureCode classifies a failure by its message.
//
// The codes are stable, so the agent can decide on the code and not on the
// wording: a refused write and a broken connection are different problems.
func failureCode(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "only select, with (cte), and show queries are allowed"):
		return codeReadOnly
	case strings.Contains(lower, "access to table") && strings.Contains(lower, "not allowed"):
		return codeTableNotAllowed
	case strings.Contains(lower, "provide safety key to confirm"):
		return codeConfirmation
	case strings.Contains(lower, "security validation failed"),
		strings.Contains(lower, "not allowed (privilege management"),
		strings.Contains(lower, "into outfile"),
		strings.Contains(lower, "multiple statements are not allowed"),
		strings.Contains(lower, "ddl"):
		return codeSecurity
	case strings.Contains(lower, "profile is required"),
		strings.Contains(lower, "unknown profile"),
		strings.Contains(lower, "unknown tool"),
		strings.Contains(lower, "invalid identifier"),
		strings.Contains(lower, "is required"),
		strings.Contains(lower, "empty query"):
		return codeInvalidArguments
	case strings.Contains(lower, "access denied"),
		strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "no such host"),
		strings.Contains(lower, "unknown column"),
		strings.Contains(lower, "doesn't exist"),
		strings.HasPrefix(lower, "error 1"):
		return codeDatabase
	}
	return codeToolError
}

// newRequestID generates the correlation identifier of a call.
func newRequestID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return "req-" + hex.EncodeToString(b[:])
}

// firstLine returns the first non-empty line of a text.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
