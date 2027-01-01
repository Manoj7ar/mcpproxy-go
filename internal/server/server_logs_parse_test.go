package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/smart-mcp-proxy/mcpproxy-go/internal/config"
	"github.com/smart-mcp-proxy/mcpproxy-go/internal/diagnostics"
	"github.com/smart-mcp-proxy/mcpproxy-go/internal/logs"
)

// Two lines in the format the per-server log file is written in.
const (
	fileLogErrorLine = `2026-12-07T13:33:59.301-05:00 | ERROR | core/connection.go:360 | Connection failed | {"server": "everything", "transport": "stdio"}`
	fileLogInfoLine  = `2026-12-07T13:33:59.412Z | INFO | core/monitoring.go:57 | stderr stream closed | {"server": "everything"}`
)

// parseLogLine only knew "2025-01-20 15:04:05 [LEVEL] message", a format the
// file logger never writes, so every entry came back as INFO with the time of
// the request and the whole line as its message.
func TestParseLogLine_ReadsTimestampAndLevelFromFileFormat(t *testing.T) {
	entry := parseLogLine(fileLogErrorLine, "everything")

	want, err := time.Parse(time.RFC3339Nano, "2026-12-07T13:33:59.301-05:00")
	require.NoError(t, err)
	assert.True(t, entry.Timestamp.Equal(want), "timestamp = %s, want %s", entry.Timestamp, want)
	assert.Equal(t, "ERROR", entry.Level)
	assert.Equal(t, `core/connection.go:360 | Connection failed | {"server": "everything", "transport": "stdio"}`, entry.Message,
		"the timestamp and level are not repeated in the message")
	assert.Equal(t, "everything", entry.Server)
}

// A line that is not a log record keeps the old fallback.
func TestParseLogLine_UnknownFormatKeepsWholeLine(t *testing.T) {
	for _, line := range []string{
		"    at connect (index.js:12:3)",
		"not a time | ERROR | message",
		"2026-12-07T13:33:59.301Z | LOUD | message",
		`{"level":"error","msg":"no timestamp"}`,
	} {
		entry := parseLogLine(line, "everything")
		assert.Equal(t, "INFO", entry.Level, line)
		assert.Equal(t, line, entry.Message, line)
	}
}

// The parser is checked against the real writer, in both of its formats.
func TestParseLogLine_MatchesThePerServerLogWriter(t *testing.T) {
	for _, tc := range []struct {
		name string
		json bool
	}{{"console", false}, {"json", true}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.LogConfig{LogDir: t.TempDir(), Level: "info", EnableFile: true, MaxSize: 1, MaxBackups: 1, MaxAge: 1, JSONFormat: tc.json}
			logger, closer, err := logs.NewUpstreamServerLogger(cfg, "svc")
			require.NoError(t, err)

			// The JSON format keeps whole seconds only.
			before := time.Now().Truncate(time.Second)
			logger.Warn("Retrying connection")
			logger.Error("Connection failed", zap.String("transport", "stdio"))
			require.NoError(t, logger.Sync())
			require.NoError(t, closer.Close())
			after := time.Now()

			data, err := os.ReadFile(filepath.Join(cfg.LogDir, logs.ServerLogFilename("svc")))
			require.NoError(t, err)
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			require.Len(t, lines, 2)

			warn := parseLogLine(lines[0], "svc")
			failed := parseLogLine(lines[1], "svc")
			assert.Equal(t, "WARN", warn.Level)
			assert.Equal(t, "ERROR", failed.Level)
			for _, entry := range []time.Time{warn.Timestamp, failed.Timestamp} {
				assert.False(t, entry.Before(before) || entry.After(after), "timestamp %s is not when the line was written (%s to %s)", entry, before, after)
			}
			assert.Contains(t, failed.Message, "Connection failed")
			if tc.json {
				assert.Equal(t, lines[1], failed.Message, "a JSON record is kept whole")
			} else {
				assert.NotContains(t, failed.Message, "| ERROR |")
			}
		})
	}
}

// `upstream logs --follow` polls GetServerLogs and prints the entries it has
// not seen, keyed on timestamp, level and message. With the time of the
// request as the timestamp, every poll looked new and the tail was printed
// again each second.
func TestGetServerLogs_SameEntriesOnEveryRead(t *testing.T) {
	const serverName = "everything"
	srv, logDir := newLogsTestServer(t, serverName)
	require.NoError(t, os.WriteFile(
		filepath.Join(logDir, logs.ServerLogFilename(serverName)),
		[]byte(fileLogErrorLine+"\n"+fileLogInfoLine+"\n"), 0o600))

	ensureLogsClient(t, srv, serverName)
	first, err := srv.GetServerLogs(serverName, 10)
	require.NoError(t, err)
	require.Len(t, first, 2)
	assert.Equal(t, "ERROR", first[0].Level)
	assert.Equal(t, "INFO", first[1].Level)

	ensureLogsClient(t, srv, serverName)
	second, err := srv.GetServerLogs(serverName, 10)
	require.NoError(t, err)
	require.Len(t, second, 2)
	for i := range first {
		assert.True(t, first[i].Timestamp.Equal(second[i].Timestamp),
			"entry %d changed its timestamp between two reads: %s then %s", i, first[i].Timestamp, second[i].Timestamp)
	}
}

// The "show last log lines" fixer renders the lines as written: it must keep
// the timestamp and level that GetServerLogs now moves out of the message.
func TestDiagnosticFixer_StdioShowLastLogs_KeepsTimestampAndLevel(t *testing.T) {
	const serverName = "everything"
	logDir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(logDir, logs.ServerLogFilename(serverName)),
		[]byte(fileLogErrorLine+"\n"), 0o600))

	srv := newFixerTestServer(t, serverName, logDir)
	ensureFixerClient(t, srv, serverName)
	res, err := diagnostics.InvokeFixer(context.Background(), "stdio_show_last_logs", diagnostics.FixRequest{
		ServerID: serverName,
		Mode:     diagnostics.ModeExecute,
	})
	require.NoError(t, err)
	require.Equal(t, diagnostics.OutcomeSuccess, res.Outcome, res.FailureMsg)
	assert.Contains(t, res.Preview, fileLogErrorLine)
}
