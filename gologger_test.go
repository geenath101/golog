package golog

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// Here this Logger builds a logger that writes into a buffer not stdout, so test can read whats looged.
func newTestLogger(t *testing.T, level string) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	logger := New(Config{
		Service: "test-service",
		Env:     "test",
		Version: "1.0.0",
		Level:   level,
		Output:  buf,
	})
	return logger, buf
}

// readLine turns the buffer into map , per log line
func readLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("log line is not a valid JSON: %v\nline: %s", err, raw)
		}
		lines = append(lines, m)
	}
	return lines
}

// onlyLine checks that exactly one line was logged and returns it
func onlyLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	lines := readLines(t, buf)
	if len(lines) != 1 {
		t.Fatalf("expected 1 log line , got %d:\n%s", len(lines), buf.String())
	}
	return lines[0]
}

// wantfield failes if the field is missing or has wrong value
func wantField(t *testing.T, line map[string]any, key string, want any) {
	t.Helper()
	got, ok := line[key]
	if !ok {
		t.Errorf("field %q is missing ; line = %v", key, line)
		return
	}

	if got != want {
		t.Errorf("field %q = %v , want = %v", key, got, want)
	}
}

// no Fields fails the test if the field is present
func noField(t *testing.T, line map[string]any, key string) {
	t.Helper()
	if v, ok := line[key]; ok {
		t.Errorf("field %q should not be there , but got %v", key, v)
	}
}

// Testing for basic output

func Test_JSONWithStandardFields(t *testing.T) {
	logger, buf := newTestLogger(t, "info")
	logger.Info("testing hello", "order_id", "A12")
	line := onlyLine(t, buf)
	wantField(t, line, "msg", "testing hello")
	wantField(t, line, "level", "INFO")
	wantField(t, line, "service", "test-service")
	wantField(t, line, "env", "test")
	//wantField(t, line, "version", "1.0.0")
	wantField(t, line, "order_id", "A12")

	if _, ok := line["source"]; !ok {
		t.Error("expected a source field because AddSource is on")
	}

}

// Context fields

func TestContext_FieldIsAdded(t *testing.T) {
	logger, buf := newTestLogger(t, "info")
	ctx := AddContext(context.Background(), slog.String("request_id", "abc-123"))
	logger.InfoContext(ctx, "order  created")
	line := onlyLine(t, buf)
	wantField(t, line, "request_id", "abc-123")
}

// Two requests start from the same root context. Each adds its own fields later. Should not mix them down the line
func TestContext_BranchesDoNotLeak(t *testing.T) {
	logger, buf := newTestLogger(t, "info")
	parent := AddContext(context.Background(), slog.String("request_id", "abc-123"))

	ctxA := AddContext(parent, slog.String("user_id", "alice"))
	ctxB := AddContext(parent, slog.String("user_id", "bob"))

	logger.InfoContext(ctxA, "from A")
	logger.InfoContext(ctxB, "from B")

	lines := readLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	wantField(t, lines[0], "user_id", "alice")
	wantField(t, lines[1], "user_id", "bob")
}

// This is the test for the WithAttrs override.
// If you delete contextHandler.WithAttrs, this test fails.
func TestContext_SurvivesLoggerWith(t *testing.T) {
	logger, buf := newTestLogger(t, "info")
	ctx := AddContext(context.Background(), slog.String("request_id", "abc-123"))

	child := logger.With("component", "payments")
	child.InfoContext(ctx, "payment taken")

	line := onlyLine(t, buf)
	wantField(t, line, "component", "payments")
	wantField(t, line, "request_id", "abc-123")
}

// This is the test for the WithGroup override.
// If contextHandler.WithGroup is deleted or misspelled, the promoted
// JSONHandler.WithGroup returns an unwrapped handler and request_id disappears.
func TestContext_SurvivesLoggerWithGroup(t *testing.T) {
	logger, buf := newTestLogger(t, "info")
	ctx := AddContext(context.Background(), slog.String("request_id", "abc-123"))

	grouped := logger.WithGroup("http")
	grouped.InfoContext(ctx, "request handled", "path", "/orders")

	line := onlyLine(t, buf)
	// Attrs added after WithGroup, including the context ones, are nested under the group:
	// {"msg":"request handled", "http":{"path":"/orders","request_id":"abc-123"}, ...}
	group, ok := line["http"].(map[string]any)
	if !ok {
		t.Fatalf("expected an \"http\" group object; line = %v", line)
	}
	wantField(t, group, "path", "/orders")
	wantField(t, group, "request_id", "abc-123")
}
