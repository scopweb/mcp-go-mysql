package main

import (
	"log"
)

func handleMessage(client *profileClients, msg *MCPMessage) *MCPMessage {
	log.Printf("Handling method: %s", msg.Method)

	switch msg.Method {
	case "initialize":
		log.Println("-> initialize")

		// Extract client's protocol version and negotiate
		clientVersion := ""
		if params, ok := msg.Params.(map[string]interface{}); ok {
			if v, ok := params["protocolVersion"].(string); ok && v != "" {
				clientVersion = v
			}
		}

		// MCP spec: Server MUST respond with the same version if supported,
		// or another supported version (latest) if not.
		negotiatedVersion := LatestProtocolVersion
		if isSupportedProtocolVersion(clientVersion) {
			negotiatedVersion = clientVersion
		}
		log.Printf("Client protocol version: %s -> negotiated: %s", clientVersion, negotiatedVersion)

		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Result: map[string]interface{}{
				"protocolVersion": negotiatedVersion,
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]interface{}{
					"name":    ServerName,
					"version": Version,
				},
				"instructions": "MySQL/MariaDB MCP server. Use profiles to list connection names. Pass profile on every database call in multi-profile mode; there is no active-profile switch. Available tools:\n" +
					"- query: Execute read-only SELECT, WITH (CTE), and SHOW queries\n" +
					"- execute: Run INSERT/UPDATE/DELETE statements inside a transaction (operations affecting more than MAX_SAFE_ROWS rows require confirm_key; without it the changes are rolled back)\n" +
					"- tables: List all tables with metadata (type, engine, row count)\n" +
					"- describe: Show table structure (columns, types, keys, constraints)\n" +
					"- views: List all database views\n" +
					"- indexes: Show indexes and cardinality for a table\n" +
					"- explain: Get EXPLAIN execution plan (SELECT queries only)\n" +
					"- count: Count rows in a table\n" +
					"- sample: Get sample rows from a table (default 10, max 100)\n" +
					"- database_info: Get server version, user, hostname, port, and database name\n\n" +
					"Workflow: Use 'tables' and 'describe' to explore the schema before writing queries. " +
					"Use 'query' for all read operations (including filtered counts via SELECT COUNT(*) ... WHERE). " +
					"Use 'explain' to optimize slow queries. " +
					"Use 'execute' only for data modifications. " +
					"Security: statements are classified by their leading verb. Privilege management " +
					"(GRANT/REVOKE/CREATE USER/SET/FLUSH), filesystem access (LOAD DATA, INTO OUTFILE), " +
					"and stacked statements (multiple ';' in one call) are always rejected. DDL is " +
					"rejected unless ALLOW_DDL=true. The primary security boundary is the MySQL user's " +
					"own grants — give it only the privileges it actually needs.",
			},
		}

	case "ping":
		log.Println("-> ping")
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Result:  map[string]interface{}{},
		}

	case "tools/list":
		log.Println("-> tools/list")
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Result: map[string]interface{}{
				"tools": client.tools(),
			},
		}

	case "tools/call":
		log.Println("-> tools/call")
		return handleToolCall(client, msg)

	case "notifications/initialized":
		log.Println("-> notifications/initialized (ignored)")
		return nil // No response for notifications

	default:
		log.Printf("Unknown method: %s", msg.Method)
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Error: &MCPError{
				Code:    -32601,
				Message: "Method not found",
			},
		}
	}
}

func handleToolCall(client *profileClients, msg *MCPMessage) *MCPMessage {
	params, ok := msg.Params.(map[string]interface{})
	if !ok {
		log.Printf("Invalid params: %+v", msg.Params)
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Error: &MCPError{
				Code:    -32602,
				Message: "Invalid params",
			},
		}
	}

	toolName, ok := params["name"].(string)
	if !ok {
		log.Printf("Missing tool name")
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Error: &MCPError{
				Code:    -32602,
				Message: "Missing tool name",
			},
		}
	}

	arguments, ok := params["arguments"].(map[string]interface{})
	if !ok {
		arguments = make(map[string]interface{}) // Empty map if not provided
	}
	log.Printf("Executing tool: %s with args: %+v", toolName, arguments)

	result, err := client.call(toolName, arguments)

	if err != nil {
		log.Printf("Error in %s: %v", toolName, err)
		// MCP spec: Tool execution errors should use isError: true in result,
		// NOT JSON-RPC protocol errors. Protocol errors are for transport/parsing issues.
		// Errors are returned verbatim — driver/database messages are useful for
		// the LLM to self-correct (typos in column names, wrong types, etc.).
		// The common envelope travels in structuredContent with a coded error.
		return &MCPMessage{
			JSONRpc: JSONRPCVer,
			ID:      msg.ID,
			Result: ToolResponse{
				Content: []ContentItem{
					{
						Type: "text",
						Text: err.Error(),
					},
				},
				StructuredContent: envelopeOf(toolName, toolResult{Text: err.Error()}, true),
				IsError:           true,
			},
		}
	}

	log.Printf("Tool %s executed successfully", toolName)
	return &MCPMessage{
		JSONRpc: JSONRPCVer,
		ID:      msg.ID,
		Result: ToolResponse{
			Content: []ContentItem{
				{
					Type: "text",
					Text: result.Text,
				},
			},
			StructuredContent: envelopeOf(toolName, result, false),
		},
	}
}
