package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A per-server log line can be longer than bufio.Scanner's default 64 KB
// token: the launcher pumps child output lines of up to 1 MiB into this file.
// One such line used to fail every whole-file tail with "token too long" until
// the file rotated.
func TestReadUpstreamServerLogTail_LineLongerThan64KB(t *testing.T) {
	cfg := DefaultLogConfig()
	cfg.LogDir = t.TempDir()

	const serverName = "chatty"
	long := `2026-09-16T00:00:01.000Z | INFO | stderr | {"message": "` + strings.Repeat("x", 200*1024) + `"}`
	content := strings.Join([]string{
		"2026-09-16T00:00:00.000Z | INFO | before",
		long,
		"2026-09-16T00:00:02.000Z | INFO | after",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(cfg.LogDir, ServerLogFilename(serverName)), []byte(content), 0o600))

	lines, err := ReadUpstreamServerLogTail(cfg, serverName, 10)
	require.NoError(t, err, "a long line must not fail the tail")
	require.Len(t, lines, 3)
	require.Equal(t, "2026-09-16T00:00:00.000Z | INFO | before", lines[0])
	require.Equal(t, long, lines[1], "the long line is returned whole")
	require.Equal(t, "2026-09-16T00:00:02.000Z | INFO | after", lines[2])
}
