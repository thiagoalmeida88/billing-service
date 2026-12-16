package logger_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
)

func TestNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		level slog.Level
		want  []string
	}{
		{name: "RF-06 debug keeps every record", level: slog.LevelDebug, want: []string{"DEBUG", "INFO", "WARN", "ERROR"}},
		{name: "RF-06 warn drops debug and info", level: slog.LevelWarn, want: []string{"WARN", "ERROR"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			log := logger.New(&buf, tc.level)

			log.Debug("event", slog.String("request_id", "abc-123"))
			log.Info("event", slog.String("request_id", "abc-123"))
			log.Warn("event", slog.String("request_id", "abc-123"))
			log.Error("event", slog.String("request_id", "abc-123"))

			var levels []string
			for line := range bytes.Lines(buf.Bytes()) {
				var record map[string]any
				require.NoError(t, json.Unmarshal(line, &record))
				assert.Equal(t, "event", record["msg"])
				assert.Equal(t, "abc-123", record["request_id"])
				levels = append(levels, record["level"].(string))
			}
			assert.Equal(t, tc.want, levels)
		})
	}
}
