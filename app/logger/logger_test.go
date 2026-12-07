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

// A time nested in a struct, pointer, slice or map value is not a time attribute, so ReplaceAttr never sees it:
// encoding/json writes it with its own zone, as the GetDefault and newJSONHandler comments say.
func TestJSONHandlerKeepsTheZoneOfNestedTimes(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, time.March, 4, 10, 20, 30, 0, time.FixedZone("UTC+2", 2*60*60))
	const want = "2026-03-04T10:20:30+02:00"

	var buf bytes.Buffer
	h := newJSONHandler(&buf, slog.LevelInfo)

	r := slog.NewRecord(at, slog.LevelInfo, "hello", 0)
	r.AddAttrs(
		slog.Any("struct", struct{ At time.Time }{at}),
		slog.Any("pointer", &at),
		slog.Any("slice", []time.Time{at}),
		slog.Any("map", map[string]time.Time{"at": at}),
	)
	if err := h.Handle(t.Context(), r); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	var got struct {
		Struct  struct{ At string }
		Pointer string
		Slice   []string
		Map     map[string]string
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal %q: %v", buf.String(), err)
	}
	if got.Struct.At != want || got.Pointer != want || len(got.Slice) != 1 || got.Slice[0] != want || got.Map["at"] != want {
		t.Errorf("nested times = %s, want each as %q", buf.String(), want)
	}
}

// The JSON handler refuses to write a time.Time whose year is outside [0,9999]; such a time must still log as a
// readable RFC 3339 string.
func TestJSONHandlerWritesTimesWithYearsOutside0To9999(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"after 9999", time.Date(12000, time.January, 1, 1, 0, 0, 5, time.FixedZone("UTC+1", 60*60)), "12000-01-01T00:00:00.000000005Z"},
		{"before 0", time.Date(-1, time.January, 1, 0, 0, 0, 0, time.UTC), "-0001-01-01T00:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			h := newJSONHandler(&buf, slog.LevelInfo)

			r := slog.NewRecord(tt.at, slog.LevelInfo, "hello", 0)
			r.AddAttrs(slog.Time("at", tt.at))
			if err := h.Handle(t.Context(), r); err != nil {
				t.Fatalf("Handle: %v", err)
			}

			var got map[string]any
			if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
				t.Fatalf("unmarshal %q: %v", buf.String(), err)
			}
			if got[slog.TimeKey] != tt.want {
				t.Errorf("%s field = %#v, want %q", slog.TimeKey, got[slog.TimeKey], tt.want)
			}
			if got["at"] != tt.want {
				t.Errorf("at attribute = %#v, want %q", got["at"], tt.want)
			}
		})
	}
}

// timeValuer is a slog.LogValuer that resolves to its time, as it is.
type timeValuer struct{ t time.Time }

func (v timeValuer) LogValue() slog.Value { return slog.TimeValue(v.t) }
