package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/logs"
)

// One log line over bufio.Scanner's default 64 KB token used to fail
// GetServerLogs with "token too long", which broke `upstream logs`, the Logs
// tab and the "show last log lines" fixer until the file rotated.
func TestGetServerLogs_LineLongerThan64KB(t *testing.T) {
	const serverName = "chatty"
	srv, logDir := newLogsTestServer(t, serverName)

	long := `2026-09-16T00:00:01.000Z | INFO | stderr | {"message": "` + strings.Repeat("x", 200*1024) + `"}`
	content := strings.Join([]string{
		"2026-09-16T00:00:00.000Z | INFO | before",
		long,
		"2026-09-16T00:00:02.000Z | INFO | after",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(logDir, logs.ServerLogFilename(serverName)), []byte(content), 0o600))

	ensureLogsClient(t, srv, serverName)
	entries, err := srv.GetServerLogs(serverName, 10)
	require.NoError(t, err, "a long line must not fail the read")
	require.Len(t, entries, 3)
	require.Contains(t, entries[0].Message, "before")
	require.Contains(t, entries[1].Message, strings.Repeat("x", 200*1024), "the long line is returned whole")
	require.Contains(t, entries[2].Message, "after")
}
