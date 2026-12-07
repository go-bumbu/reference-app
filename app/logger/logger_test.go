package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestJSONHandlerWritesUTCTimes(t *testing.T) {
	t.Parallel()

	// A fixed zone east of UTC, so a local time and its UTC form differ, without changing time.Local.
	at := time.Date(2026, time.March, 4, 10, 20, 30, 0, time.FixedZone("UTC+2", 2*60*60))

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

	recTime, ok := got[slog.TimeKey].(string)
	if !ok {
		t.Fatalf("%s field = %#v, want a string", slog.TimeKey, got[slog.TimeKey])
	}
	if !strings.HasSuffix(recTime, "Z") {
		t.Errorf("%s field = %q, want a UTC time ending in Z", slog.TimeKey, recTime)
	}
	parsed, err := time.Parse(time.RFC3339Nano, recTime)
	if err != nil {
		t.Fatalf("parse %s field %q: %v", slog.TimeKey, recTime, err)
	}
	if !parsed.Equal(at) {
		t.Errorf("%s field = %v, want the instant %v", slog.TimeKey, parsed, at)
	}

	if want := "2026-03-04T08:20:30Z"; got["at"] != want {
		t.Errorf("at attribute = %#v, want %q", got["at"], want)
	}

	// The formatter handler does not resolve a LogValuer, so the grouped time reaches the JSON handler as a
	// time.Time with its +02:00 offset; ReplaceAttr must convert it whatever its key or group.
	group, ok := got["g"].(map[string]any)
	if !ok {
		t.Fatalf("g field = %#v, want an object", got["g"])
	}
	if want := "2026-03-04T08:20:30Z"; group["valuer"] != want {
		t.Errorf("g.valuer attribute = %#v, want %q", group["valuer"], want)
	}
}

// timeValuer is a slog.LogValuer that resolves to its time, as it is.
type timeValuer struct{ t time.Time }

func (v timeValuer) LogValue() slog.Value { return slog.TimeValue(v.t) }
