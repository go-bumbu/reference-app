package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestJSONHandlerWritesUTCTimes(t *testing.T) {
	t.Parallel()

	// A fixed zone east of UTC, so a local time and its UTC form differ, without changing time.Local. Nanoseconds,
	// so a format that drops them shows.
	at := time.Date(2026, time.March, 4, 10, 20, 30, 123456789, time.FixedZone("UTC+2", 2*60*60))
	const want = "2026-03-04T08:20:30.123456789Z"

	var buf bytes.Buffer
	h := newJSONHandler(&buf, slog.LevelInfo)

	r := slog.NewRecord(at, slog.LevelInfo, "hello", 0)
	r.AddAttrs(slog.Time("at", at), slog.Group("g", slog.Any("valuer", timeValuer{at})))
	if err := h.Handle(t.Context(), r); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal %q: %v", buf.String(), err)
	}

	if got[slog.TimeKey] != want {
		t.Errorf("%s field = %#v, want %q", slog.TimeKey, got[slog.TimeKey], want)
	}
	if got["at"] != want {
		t.Errorf("at attribute = %#v, want %q", got["at"], want)
	}

	// A LogValuer resolves to a time.Time with its +02:00 offset; ReplaceAttr must convert it whatever its key or
	// group.
	group, ok := got["g"].(map[string]any)
	if !ok {
		t.Fatalf("g field = %#v, want an object", got["g"])
	}
	if group["valuer"] != want {
		t.Errorf("g.valuer attribute = %#v, want %q", group["valuer"], want)
	}
}

// timeValuer is a slog.LogValuer that resolves to its time, as it is.
type timeValuer struct{ t time.Time }

func (v timeValuer) LogValue() slog.Value { return slog.TimeValue(v.t) }
