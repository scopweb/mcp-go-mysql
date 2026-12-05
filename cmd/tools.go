package main

import (
	"fmt"
	"strings"

	mysql "mcp-gp-mysql/internal"
)

// Tool definitions for MCP protocol
type ToolDefinition struct {
	Name        string                 `json:"name"`
	Title       string                 `json:"title,omitempty"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

// getToolsList returns the list of available tools
func getToolsList() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "query",
			Title:       "Query Database",
			Description: "Execute a read-only statement. SELECT, WITH (CTE), and SHOW are allowed. Use execute for writes.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"sql": map[string]interface{}{
						"type":        "string",
						"description": "The SELECT SQL query to execute",
					},
				},
				"required": []string{"sql"},
			},
		},
		{
			Name:        "execute",
			Title:       "Execute Statement",
			Description: "Execute an INSERT, UPDATE, or DELETE query inside a transaction. Operations affecting more than MAX_SAFE_ROWS rows require confirm_key; without it the transaction is rolled back and no changes persist.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"sql": map[string]interface{}{
						"type":        "string",
						"description": "The SQL statement to execute (INSERT, UPDATE, DELETE)",
					},
					"confirm_key": map[string]interface{}{
						"type":        "string",
						"description": "Safety confirmation key for large operations",
					},
				},
				"required": []string{"sql"},
			},
		},
		{
			Name:        "tables",
			Title:       "List Tables",
			Description: "List all tables in the current database with their metadata (type, engine, row count, comments).",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "describe",
			Title:       "Describe Table",
			Description: "Describe the structure of a specific table, including columns, types, keys, and constraints.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"table": map[string]interface{}{
						"type":        "string",
						"description": "The name of the table to describe",
					},
				},
				"required": []string{"table"},
			},
		},
		{
			Name:        "views",
			Title:       "List Views",
			Description: "List all views in the current database.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "indexes",
			Title:       "Show Indexes",
			Description: "Show indexes for a specific table.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"table": map[string]interface{}{
						"type":        "string",
						"description": "The name of the table to show indexes for",
					},
				},
				"required": []string{"table"},
			},
		},
		{
			Name:        "explain",
			Title:       "Explain Query",
			Description: "Explain the execution plan for a query.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"sql": map[string]interface{}{
						"type":        "string",
						"description": "The SQL query to explain",
					},
				},
				"required": []string{"sql"},
			},
		},
		{
			Name:        "count",
			Title:       "Count Rows",
			Description: "Count rows in a table. For filtered counts, use 'query' with SELECT COUNT(*) ... WHERE.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"table": map[string]interface{}{
						"type":        "string",
						"description": "The table name to count rows from",
					},
				},
				"required": []string{"table"},
			},
		},
		{
			Name:        "sample",
			Title:       "Sample Rows",
			Description: "Get a sample of rows from a table (default 10 rows).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"table": map[string]interface{}{
						"type":        "string",
						"description": "The table name to sample from",
					},
					"limit": map[string]interface{}{
						"type":        "integer",
						"description": "Number of rows to return (default: 10, max: 100)",
					},
				},
				"required": []string{"table"},
			},
		},
		{
			Name:        "database_info",
			Title:       "Database Info",
			Description: "Get information about the current database connection and server.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}
}

// callClientMethod routes tool calls to the appropriate client method
func callClientMethod(client *mysql.Client, toolName string, args map[string]interface{}) (toolResult, error) {
	switch toolName {
	case "query":
		return handleQuery(client, args)
	case "execute":
		return handleExecute(client, args)
	case "tables":
		return handleTables(client)
	case "describe":
		return handleDescribe(client, args)
	case "views":
		return handleViews(client)
	case "indexes":
		return handleIndexes(client, args)
	case "explain":
		return handleExplain(client, args)
	case "count":
		return handleCount(client, args)
	case "sample":
		return handleSample(client, args)
	case "database_info":
		return handleDatabaseInfo(client)
	default:
		return toolResult{}, fmt.Errorf("unknown tool: %s", toolName)
	}
}

// handleQuery executes a SELECT query
func handleQuery(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	sql, err := getStringArg(args, "sql")
	if err != nil {
		return toolResult{}, err
	}

	if !isReadOnlyQuery(sql) {
		return toolResult{}, fmt.Errorf("only SELECT, WITH (CTE), and SHOW queries are allowed. Use 'execute' for modifications")
	}

	result, err := client.Query(sql)
	if err != nil {
		return toolResult{}, err
	}

	return toolResult{Text: formatQueryResult(result), Data: result}, nil
}

// handleExecute runs INSERT, UPDATE, DELETE queries
func handleExecute(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	sql, err := getStringArg(args, "sql")
	if err != nil {
		return toolResult{}, err
	}

	confirmKey := getOptionalString(args, "confirm_key", "")

	result, err := client.Execute(sql, confirmKey)
	if err != nil {
		return toolResult{}, err
	}

	return toolResult{Text: result.Message, Data: result}, nil
}

// handleTables lists all tables
func handleTables(client *mysql.Client) (toolResult, error) {
	tables, err := client.ListTables()
	if err != nil {
		return toolResult{}, err
	}

	if len(tables) == 0 {
		return toolResult{Text: "No tables found in the database.", Data: tables}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Found %d tables:\n\n", len(tables)))

	for _, t := range tables {
		sb.WriteString(fmt.Sprintf("• %s\n", t.Name))
		sb.WriteString(fmt.Sprintf("  Type: %s, Engine: %s, Rows: ~%d\n", t.Type, t.Engine, t.Rows))
		if t.Comment != "" {
			sb.WriteString(fmt.Sprintf("  Comment: %s\n", t.Comment))
		}
	}

	return toolResult{Text: sb.String(), Data: tables}, nil
}

// handleDescribe shows table structure
func handleDescribe(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	table, err := getStringArg(args, "table")
	if err != nil {
		return toolResult{}, err
	}

	columns, err := client.DescribeTable(table)
	if err != nil {
		return toolResult{}, err
	}

	if len(columns) == 0 {
		return toolResult{Text: fmt.Sprintf("Table '%s' not found or has no columns.", table)}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Structure of table '%s':\n\n", table))

	for _, col := range columns {
		sb.WriteString(fmt.Sprintf("• %s (%s)\n", col.Name, col.Type))
		if col.Key != "" {
			sb.WriteString(fmt.Sprintf("  Key: %s\n", col.Key))
		}
		if col.Nullable {
			sb.WriteString("  Nullable: Yes\n")
		}
		if col.Default != "" {
			sb.WriteString(fmt.Sprintf("  Default: %s\n", col.Default))
		}
		if col.Extra != "" {
			sb.WriteString(fmt.Sprintf("  Extra: %s\n", col.Extra))
		}
	}

	return toolResult{Text: sb.String(), Data: columns}, nil
}

// handleViews lists all views
func handleViews(client *mysql.Client) (toolResult, error) {
	result, err := client.Query(`
		SELECT TABLE_NAME as view_name, VIEW_DEFINITION as definition
		FROM INFORMATION_SCHEMA.VIEWS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME
	`)
	if err != nil {
		return toolResult{}, err
	}

	if result.RowCount == 0 {
		return toolResult{Text: "No views found in the database."}, nil
	}

	return toolResult{Text: formatQueryResult(result), Data: result}, nil
}

// handleIndexes shows indexes for a table
func handleIndexes(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	table, err := getStringArg(args, "table")
	if err != nil {
		return toolResult{}, err
	}

	// Enforce the ALLOWED_TABLES whitelist consistently with 'describe'.
	if err := client.ValidateTableAccess(table); err != nil {
		return toolResult{}, err
	}

	// Use prepared statement for safety
	result, err := client.QueryPrepared(`
		SELECT
			INDEX_NAME,
			COLUMN_NAME,
			NON_UNIQUE,
			SEQ_IN_INDEX,
			CARDINALITY
		FROM INFORMATION_SCHEMA.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
		ORDER BY INDEX_NAME, SEQ_IN_INDEX
	`, table)
	if err != nil {
		return toolResult{}, err
	}

	if result.RowCount == 0 {
		return toolResult{Text: fmt.Sprintf("No indexes found for table '%s'.", table)}, nil
	}

	return toolResult{Text: formatQueryResult(result), Data: result}, nil
}

// handleExplain explains query execution plan
func handleExplain(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	sql, err := getStringArg(args, "sql")
	if err != nil {
		return toolResult{}, err
	}

	if !isSelectOnly(sql) {
		return toolResult{}, fmt.Errorf("EXPLAIN only supports SELECT queries")
	}

	result, err := client.Query("EXPLAIN " + sql)
	if err != nil {
		return toolResult{}, err
	}

	return toolResult{Text: formatQueryResult(result), Data: result}, nil
}

// handleCount counts rows in a table.
// Filtered counts (with WHERE) intentionally go through the 'query' tool
// instead, so the user-provided WHERE goes through ValidateQuery and the
// stacked-statement detector like any other SELECT.
func handleCount(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	table, err := getStringArg(args, "table")
	if err != nil {
		return toolResult{}, err
	}

	// Enforce the ALLOWED_TABLES whitelist consistently with 'describe'.
	if err := client.ValidateTableAccess(table); err != nil {
		return toolResult{}, err
	}

	safeTable, err := sanitizeIdentifier(table)
	if err != nil {
		return toolResult{}, err
	}
	query := "SELECT COUNT(*) as count FROM " + safeTable

	result, err := client.Query(query)
	if err != nil {
		return toolResult{}, err
	}

	if result.RowCount > 0 && len(result.Rows) > 0 {
		if count, ok := result.Rows[0]["count"]; ok {
			return toolResult{Text: fmt.Sprintf("Count: %v rows", count), Data: map[string]any{"table": table, "count": count}}, nil
		}
	}

	return toolResult{Text: "Count: 0 rows", Data: map[string]any{"table": table, "count": 0}}, nil
}

// handleSample gets sample rows from a table
func handleSample(client *mysql.Client, args map[string]interface{}) (toolResult, error) {
	table, err := getStringArg(args, "table")
	if err != nil {
		return toolResult{}, err
	}

	// Enforce the ALLOWED_TABLES whitelist consistently with 'describe'.
	if err := client.ValidateTableAccess(table); err != nil {
		return toolResult{}, err
	}

	limit := getIntArgClamped(args, "limit", DefaultLimit, MinLimit, MaxSampleRows)

	safeTable, err := sanitizeIdentifier(table)
	if err != nil {
		return toolResult{}, err
	}
	query := fmt.Sprintf("SELECT * FROM %s LIMIT %d", safeTable, limit)
	result, err := client.Query(query)
	if err != nil {
		return toolResult{}, err
	}

	return toolResult{Text: formatQueryResult(result), Data: result}, nil
}

// handleDatabaseInfo gets database connection info
func handleDatabaseInfo(client *mysql.Client) (toolResult, error) {
	result, err := client.Query(`
		SELECT
			@@version as version,
			@@version_comment as version_info,
			DATABASE() as current_database,
			USER() as db_user,
			@@hostname as hostname,
			@@port as port
	`)
	if err != nil {
		return toolResult{}, err
	}

	if result.RowCount == 0 || len(result.Rows) == 0 {
		return toolResult{Text: "Could not retrieve database information."}, nil
	}

	row := result.Rows[0]
	var sb strings.Builder
	sb.WriteString("Database Connection Info:\n\n")
	sb.WriteString(fmt.Sprintf("• Version: %v\n", getMapValue(row, "version")))
	sb.WriteString(fmt.Sprintf("• Info: %v\n", getMapValue(row, "version_info")))
	sb.WriteString(fmt.Sprintf("• Database: %v\n", getMapValue(row, "current_database")))
	sb.WriteString(fmt.Sprintf("• User: %v\n", getMapValue(row, "db_user")))
	sb.WriteString(fmt.Sprintf("• Host: %v\n", getMapValue(row, "hostname")))
	sb.WriteString(fmt.Sprintf("• Port: %v\n", getMapValue(row, "port")))

	return toolResult{Text: sb.String(), Data: row}, nil
}

// getMapValue safely retrieves a value from a map, returning "N/A" if not found
func getMapValue(m map[string]interface{}, key string) interface{} {
	if v, ok := m[key]; ok && v != nil {
		return v
	}
	return "N/A"
}

// Helper functions

// sanitizeIdentifier returns table when it is one SQL identifier: a letter or
// underscore, then letters, digits, or underscores, at most 64 characters.
// It does not rewrite the name. Stripping characters would map two inputs
// onto one identifier.
func sanitizeIdentifier(table string) (string, error) {
	table = strings.TrimSpace(table)
	if table == "" || len(table) > 64 {
		return "", fmt.Errorf("invalid identifier %q", table)
	}
	for i, c := range table {
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		digit := c >= '0' && c <= '9'
		if i == 0 && !letter {
			return "", fmt.Errorf("invalid identifier %q", table)
		}
		if !letter && !digit {
			return "", fmt.Errorf("invalid identifier %q", table)
		}
	}
	return table, nil
}
