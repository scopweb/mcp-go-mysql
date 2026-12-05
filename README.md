# mcp-go-mysql

A Model Context Protocol (MCP) server for MySQL and MariaDB, written in Go.
Current release: **3.5.0**. Lets Claude Desktop (or any MCP client) explore and
modify a database through a small, well-defined set of tools.

## Multiple connection profiles (one MCP entry)

The server first looks for `mysql-profiles.json` in its installation root (the
executable's directory, or its parent if the executable is in `dist` or `bin`).
If absent, it uses `MYSQL_PROFILES_FILE` when set, otherwise
`%APPDATA%/Claude/mysql-profiles.json` on Windows. An invalid or unreadable file
fails startup rather than silently selecting another database configuration.

The profiles file contains:

```json
{
  "profiles": {
    "sales": {
      "MYSQL_HOST": "localhost",
      "MYSQL_PORT": "3306",
      "MYSQL_USER": "sales_app",
      "MYSQL_PASSWORD": "your-password",
      "MYSQL_DATABASE": "sales",
      "MAX_SAFE_ROWS": "100",
      "ALLOW_DDL": "false"
    }
  }
}
```

Configure one Claude Desktop entry:

```json
{
  "mcpServers": {
    "mysql": {
      "command": "C:\\MCPs\\clone\\mcp-go-mysql\\dist\\mysql-mcp-3.4.0.exe",
      "env": {
        "MYSQL_PROFILES_FILE": "C:\\Users\\YourUser\\AppData\\Roaming\\Claude\\mysql-profiles.json",
        "LOG_PATH": "C:\\Users\\YourUser\\AppData\\Local\\mcp-go-mysql\\logs\\mysql-mcp.log"
      }
    }
  }
}
```

Call `profiles` to list names (no credentials or database connection). Every
other tool requires `profile`, e.g. `query` with
`{"profile":"sales","sql":"SELECT 1"}`. There is no global active profile.
Clients and connection pools are independent and created on first use; shutdown
closes all pools. Calls are dispatched serially. Profiles are loaded at startup;
restart the MCP after changing the file.

Each profile accepts string settings `MYSQL_HOST`, `MYSQL_PORT`, `MYSQL_USER`,
`MYSQL_PASSWORD`, `MYSQL_DATABASE`, `DB_TYPE`, `DB_USE_TLS`, `MAX_SAFE_ROWS`,
`SAFETY_KEY`, `ALLOWED_TABLES`, and `ALLOW_DDL`. Host, user, and database are required.
Missing settings use the normal defaults, **not another profile or process-level
credentials/policy**. `LOG_PATH` is process-wide, set on the MCP entry.
Keep the profiles file private and outside version control.

When no profiles file is discovered and `MYSQL_PROFILES_FILE` is unset, existing environment-based configuration still
works; `profile` is optional and the connection is called `default`. Startup no
longer probes the database, so an unavailable database does not delay MCP discovery.
One configured entry means one process per client connection; if a desktop client
opens two connections, it can still launch two processes.

### Optional secrets in `.env` (backward compatible)

Existing profiles with a literal `MYSQL_PASSWORD` or `SAFETY_KEY` keep working.
To separate secrets, replace the literal with a variable reference:

```json
{
  "profiles": {
    "sales": {
      "MYSQL_HOST": "localhost",
      "MYSQL_USER": "sales_app",
      "MYSQL_DATABASE": "sales",
      "MYSQL_PASSWORD_ENV": "MYSQL_SALES_PASSWORD",
      "SAFETY_KEY_ENV": "MYSQL_SALES_SAFETY_KEY"
    }
  }
}
```

The corresponding `.env` contains:

```dotenv
MYSQL_SALES_PASSWORD='your-password'
MYSQL_SALES_SAFETY_KEY='your-confirmation-key'
```

Only `MYSQL_PASSWORD_ENV` and `SAFETY_KEY_ENV` are secret references. Do not set
both a literal and its `_ENV` reference in the same profile. A missing referenced
variable is a configuration error; an explicitly empty variable remains empty.
The server does not guess or reuse another profile's credentials.

`.env` search order (first existing file wins; files are not merged):

1. MCP installation root, alongside the preferred `mysql-profiles.json`.
2. Directory of `MYSQL_PROFILES_FILE`, if explicitly configured.
3. `%APPDATA%/Claude/.env` on Windows.
4. Working-directory `.env`, for older installations.

Existing process variables take precedence, including explicit empty values.
The parser accepts `KEY=value`, optional `export`, single/double quotes, blank
lines and comments. An unquoted `#` starts a comment only at the start of the value
or after whitespace. Values are single-line and literal: no interpolation,
escape decoding or shell execution. Use the other quote style if a value contains
a quote. Invalid syntax reports a line number without printing the secret value.

Loading is idempotent: it does not rewrite either file or override already-set
variables. Without a discovered profiles file, the legacy `MYSQL_HOST`,
`MYSQL_USER`, `MYSQL_PASSWORD`, etc. configuration still works, including `.env`.
An explicitly configured but missing profiles file is an error, as before.

`.gitignore` excludes `.env` and `.env.*` (except `.env.example`); this prevents
accidental commits, not AI access. Enforce read restrictions in the agent's file
and terminal tools separately. The MCP itself must retain access to load secrets.

## Security model

Two layers — and only two. Any extra "regex of dangerous patterns" was removed
because it traded clarity and false positives for protection that the database
already provides better.

**Layer 1 — MySQL grants (primary).** This is the real boundary. The MCP
connects with a dedicated user; that user's privileges decide what is actually
possible. A user without `FILE` cannot read `/etc/passwd` no matter how the
SQL is phrased. A user without `CREATE USER` cannot create users. Get this
layer right and most of the rest is paranoia.

**Layer 2 — Verb classifier (this code).** A defence-in-depth layer for the
case where layer 1 is misconfigured (root user, too-broad grants, …). Every
statement is classified by its leading SQL verb after comments are stripped.
The classifier:

- **Always rejects** privilege management and filesystem access:
  `GRANT`, `REVOKE`, `SET`, `FLUSH`, `RESET`, `KILL`, `SHUTDOWN`, `LOAD`,
  `HANDLER`, `INSTALL`, `UNINSTALL`, `LOCK`, `UNLOCK`. Also rejects
  `INTO OUTFILE` / `INTO DUMPFILE` clauses inside otherwise-legal SELECTs.
- **Rejects DDL** (`CREATE`, `DROP`, `ALTER`, `TRUNCATE`, `RENAME`) unless
  `ALLOW_DDL=true`.
- **Rejects stacked statements** (`SELECT 1; DROP DATABASE foo`).
- **Rejects unknown verbs** — it's a whitelist, not a blacklist.
- **Allows** `SELECT/WITH/SHOW/DESCRIBE/EXPLAIN/USE` and
  `INSERT/UPDATE/DELETE/REPLACE/CALL`.

Plus: an `UPDATE` or `DELETE` that ends up affecting more than `MAX_SAFE_ROWS`
rows is executed inside an explicit transaction and requires `confirm_key` to
commit. Without the key the transaction is rolled back, so the changes never
persist. This catches the "oops, I forgot the WHERE" case without trying to
parse the SQL.

What the classifier deliberately does **not** do:

- It does not pattern-match for `SLEEP`, `BENCHMARK`, `EXTRACTVALUE`, etc.
  These are legitimate SQL functions; the classic "time-based blind injection"
  threat model assumes user input is being concatenated into SQL by an
  application — that's not what's happening here. The MCP client is the LLM,
  and it writes whole statements directly.
- It does not try to detect missing `WHERE` clauses with regex (those checks
  had bugs and false positives). The row-count gate covers the same use case
  more reliably.

## Recommended MySQL user

```sql
-- Create a dedicated user
CREATE USER 'mcp_user'@'%' IDENTIFIED BY 'secure_password';

-- Minimum privileges for read-only usage
GRANT SELECT, SHOW VIEW ON your_database.* TO 'mcp_user'@'%';

-- Read + write (most common)
GRANT SELECT, INSERT, UPDATE, DELETE, SHOW VIEW
  ON your_database.* TO 'mcp_user'@'%';

-- DDL (only if you actually want Claude to alter the schema)
GRANT CREATE, ALTER, DROP, INDEX ON your_database.* TO 'mcp_user'@'%';

FLUSH PRIVILEGES;
```

Do **not** use `root` or any user with `GRANT OPTION` / `FILE` /
`CREATE USER` / `SUPER`. The classifier blocks the obvious abuses but the
grants are what stops them at the source.

## Tools

| Tool            | What it does                                                           |
|-----------------|------------------------------------------------------------------------|
| `query`         | Run a SELECT/WITH/SHOW. Read-only.                                     |
| `execute`       | Run INSERT/UPDATE/DELETE. Asks for `confirm_key` past `MAX_SAFE_ROWS`. |
| `tables`        | List tables with metadata.                                             |
| `describe`      | Show columns, types, keys for one table.                               |
| `views`         | List views.                                                            |
| `indexes`       | Show indexes for a table.                                              |
| `explain`       | EXPLAIN a SELECT.                                                      |
| `count`         | `SELECT COUNT(*)` on a table. For filtered counts, use `query`.        |
| `sample`        | First N rows of a table (default 10, max 100).                         |
| `database_info` | Server version, current user, host, port, database.                    |

### The common envelope

Every tool response publishes the **common envelope** of 13 fields in
`structuredContent`:

| Field         | What it carries                                                     |
|---------------|---------------------------------------------------------------------|
| `success`     | whether the operation went through                                  |
| `summary`     | **one line**: the first thing the agent reads                       |
| `command`     | the tool that ran                                                   |
| `path`        | empty: this server has no path of its own                           |
| `exitCode`    | `0`: there is no process to exit                                    |
| `durationMs`  | `0`: the server does not measure it                                 |
| `timedOut`    | whether the statement hit the time limit                            |
| `truncated`   | whether the answer was cut                                          |
| `stdout`      | the literal text of the answer                                      |
| `stderr`      | the literal error text, when the call failed                        |
| `data`        | the structured payload: the rows, the table list, the column list    |
| `errors`      | coded failures: `[{code, message}]`                                 |
| `requestId`   | correlation with the server log (`req-<hex>`)                        |

Two invariants a client can rely on: `success=true` means `errors` is empty, and
`success=false` means there is at least one error with a `code` and a `message`.
A failure the agent cannot explain is a failure it cannot fix.

Error codes are stable: `invalid_arguments`, `read_only_violation`,
`security_violation`, `table_not_allowed`, `confirmation_required`,
`database_error`, `tool_error`. The agent decides on the code, not on the
wording.

The structured payload travels **inside `data`**, next to the prose: the rows of
a query, the table list, the column list, the count. The text of the response
does not change, so nothing that reads it today breaks.

## Install

```bash
git clone https://github.com/scopweb/mcp-go-mysql.git
cd mcp-go-mysql
go mod tidy
go build -o mysql-mcp ./cmd
go test ./...
```

## Configuration

`.env` in the project directory, or environment variables in the Claude
Desktop config.

| Variable          | Required | Default                       | Notes                                     |
|-------------------|----------|-------------------------------|-------------------------------------------|
| `MYSQL_HOST`      | yes      | `localhost`                   |                                           |
| `MYSQL_PORT`      | no       | `3306`                        |                                           |
| `MYSQL_USER`      | yes      | —                             | The dedicated user, not root.             |
| `MYSQL_PASSWORD`  | yes      | —                             |                                           |
| `MYSQL_DATABASE`  | yes      | —                             | Default schema.                           |
| `LOG_PATH`        | no       | `%LOCALAPPDATA%\mcp-go-mysql\logs\mysql-mcp.log` | Used as given; the folder is created. `off` disables file logging (stderr only). |
| `ALLOWED_TABLES`  | no       | empty (= all tables allowed)  | Whitelist for the identifier-based tools (`describe`, `count`, `sample`, `indexes`). See note below. |
| `ALLOW_DDL`       | no       | `false`                       | `true` lets DDL through the classifier.   |
| `SAFETY_KEY`      | no       | random per start              | Required for >`MAX_SAFE_ROWS` writes. See note below. |
| `MAX_SAFE_ROWS`   | no       | `100`                         |                                           |

**`ALLOWED_TABLES`** is enforced only by the tools that take a table name
directly (`describe`, `count`, `sample`, `indexes`). It is **not** an access
boundary for the raw-SQL tools (`query`, `execute`, `explain`), which accept
arbitrary statements — restricting *which data* a session can read or write is
the job of the MySQL user's own `GRANT`s, not this list.

**`SAFETY_KEY`** has no hardcoded default. If you don't set it, the server
generates a random key at startup and logs a warning; large writes
(>`MAX_SAFE_ROWS` rows) then cannot be confirmed at all until you set
`SAFETY_KEY` to a value of your choosing.

## Claude Desktop

Configuration file:

| OS      | Path                                                            |
|---------|-----------------------------------------------------------------|
| Windows | `%APPDATA%\Claude\claude_desktop_config.json`                   |
| macOS   | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Linux   | `~/.config/Claude/claude_desktop_config.json`                   |

```json
{
  "mcpServers": {
    "mysql": {
      "command": "C:\\path\\to\\mysql-mcp.exe",
      "args": [],
      "env": {
        "MYSQL_HOST": "localhost",
        "MYSQL_PORT": "3306",
        "MYSQL_USER": "mcp_user",
        "MYSQL_PASSWORD": "secure_password",
        "MYSQL_DATABASE": "your_database",
        "SAFETY_KEY": "your-own-key",
        "MAX_SAFE_ROWS": "100"
      }
    }
  }
}
```

Restart Claude Desktop. In a new chat: "What MySQL tools are available?"
should list ten tools.

## OpenCode

Local stdio MCP. Config file (`opencode.json` or `opencode.jsonc`):

| Scope   | Path                                      |
|---------|-------------------------------------------|
| Global  | `~/.config/opencode/opencode.json`        |
| Project | `opencode.json` in the project root       |

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "mysql": {
      "type": "local",
      "command": ["C:\\path\\to\\mysql-mcp.exe"],
      "enabled": true,
      "environment": {
        "MYSQL_HOST": "localhost",
        "MYSQL_PORT": "3306",
        "MYSQL_USER": "mcp_user",
        "MYSQL_PASSWORD": "secure_password",
        "MYSQL_DATABASE": "your_database",
        "SAFETY_KEY": "your-own-key",
        "MAX_SAFE_ROWS": "100"
      }
    }
  }
}
```

On macOS/Linux use `"command": ["/path/to/mysql-mcp"]`. Restart OpenCode (or start a new session) so the server is picked up. See [OpenCode MCP docs](https://opencode.ai/docs/mcp-servers/).

## Grok Builder / Grok TUI

Grok supports MCP servers via stdio. Configure it through Grok's settings or the TUI (usually under `~/.grok/` or the interface).

Use the same parameters as other clients:

```json
{
  "mcpServers": {
    "mysql": {
      "command": "/path/to/mysql-mcp",
      "args": [],
      "env": {
        "MYSQL_HOST": "localhost",
        "MYSQL_PORT": "3306",
        "MYSQL_USER": "mcp_user",
        "MYSQL_PASSWORD": "secure_password",
        "MYSQL_DATABASE": "your_database",
        "SAFETY_KEY": "your-own-key",
        "MAX_SAFE_ROWS": "100"
      }
    }
  }
}
```

For the current way to register MCP servers in Grok, refer to the Grok TUI documentation.

## Examples

```sql
-- Allowed
SELECT * FROM products WHERE category = 'electronics' LIMIT 10
UPDATE orders SET status = 'shipped' WHERE order_id = 12345
WITH t AS (SELECT 1) SELECT * FROM t

-- Allowed, but >MAX_SAFE_ROWS rows → asks for confirm_key
UPDATE products SET discount = 0.1 WHERE category = 'clearance'

-- Rejected: privilege management
GRANT ALL ON *.* TO 'evil'@'%'
CREATE USER 'foo'@'%' IDENTIFIED BY 'bar'
SET PASSWORD FOR 'root'@'localhost' = PASSWORD('x')
FLUSH PRIVILEGES

-- Rejected: filesystem
LOAD DATA INFILE '/etc/passwd' INTO TABLE x
SELECT * FROM users INTO OUTFILE '/tmp/data'

-- Rejected: stacked
SELECT 1; DROP DATABASE foo

-- Rejected unless ALLOW_DDL=true
DROP TABLE users
ALTER TABLE users ADD COLUMN x INT
```

## Tests

```bash
go test ./...                       # everything
go test -v ./cmd/security/...       # security and dependency tests
```

`cmd/security/dependencies_test.go` checks that `go.mod` stays limited to the MySQL driver and that `go.sum` is well formed.

## Project layout

```
cmd/                     MCP protocol layer (stdin/stdout JSON-RPC)
  main.go                Entry point, .env loader, logging
  handlers.go            initialize / tools/list / tools/call
  tools.go               Tool definitions and dispatch
  format.go              Result formatting
  sqlcheck.go            Leading-verb gates for query and explain
internal/                Database client and policy
  client.go              Connection, classifier, ValidateQuery
  timeout.go             Per-operation timeouts
  db_compat.go           MySQL vs MariaDB detection and DSN
cmd/security/            Classifier and dependency-integrity tests
docs/                    Architecture, security, safety-gate verification
website/                 Documentation site (Astro Starlight)
```

## Troubleshooting

| Symptom                                | Likely cause                                          |
|----------------------------------------|-------------------------------------------------------|
| `connection refused`                   | MySQL is not running on the configured host/port.     |
| `access denied`                        | Wrong credentials or grants don't cover the schema.   |
| `statement "X" is not allowed`         | A forbidden verb (GRANT, SET, LOAD, …). Use grants.   |
| `DDL operations are blocked`           | Set `ALLOW_DDL=true` if you really want this.         |
| `multiple statements are not allowed`  | Split your call into separate `query`/`execute` runs. |
| `operation affects N rows (>M)`        | Pass `confirm_key` matching `SAFETY_KEY`. Without it the transaction is rolled back and no changes are committed. |

Logs go to `LOG_PATH`. Without it the server writes to a fixed per-user folder
(`%LOCALAPPDATA%\mcp-go-mysql\logs\mysql-mcp.log` on Windows,
`$XDG_STATE_HOME/mcp-go-mysql/mysql-mcp.log` elsewhere) — never in the client's
working directory, so launching the server from different projects does not
scatter log files across the disk. The file is rotated to `mysql-mcp.log.1` when
it passes 10 MiB. Set `LOG_PATH=off` to log to stderr only.

## License

MIT — see LICENSE.
