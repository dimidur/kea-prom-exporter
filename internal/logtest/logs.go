// Package logtest provides a logger that discards everything and one that
// keeps every record, for a test to read back as data.
package logtest

// Loggers for tests: one that discards everything, and one that keeps each
// record's level, message and attributes.
//
// One reason to change: what a test reads back from a log record.

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"
)

// QuietLogger discards everything.
var QuietLogger = slog.New(slog.DiscardHandler)

// Record is a log record a capturing logger kept: its level, message and
// attributes, and the time it was logged. Attrs holds each attribute by key;
// an attribute inside a group is keyed by the group names and its own, joined
// by dots, so a top-level key "a.b" and key "b" in group "a" share an entry. A
// key given twice keeps its last value.
type Record struct {
	Level   slog.Level
	Message string
	Attrs   map[string]slog.Value
	logged  time.Time
}

// Records is what a capturing logger kept, in the order logged. It is safe
// for concurrent use.
type Records struct {
	mu   sync.Mutex
	kept []Record
}

// All returns every record kept, in the order logged.
func (r *Records) All() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.kept)
}

// Values returns the value of attribute, as text, on each record whose
// message is message, in the order logged. A record without the attribute
// adds nothing.
func (r *Records) Values(message, attribute string) []string {
	var values []string
	for _, record := range r.All() {
		if value, ok := record.Attrs[attribute]; ok && record.Message == message {
			values = append(values, value.String())
		}
	}
	return values
}

// Has reports whether a record kept is at level with message message and
// holds every attribute of attrs, each equal to its own.
func (r *Records) Has(level slog.Level, message string, attrs ...slog.Attr) bool {
	return slices.ContainsFunc(r.All(), func(record Record) bool {
		return record.Level == level && record.Message == message && holds(record, attrs)
	})
}

// holds reports whether record has every attribute of attrs, each equal to
// its own.
func holds(record Record, attrs []slog.Attr) bool {
	for _, attr := range attrs {
		if value, ok := record.Attrs[attr.Key]; !ok || !value.Equal(attr.Value) {
			return false
		}
	}
	return true
}

// keep adds record to what was kept.
func (r *Records) keep(record Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kept = append(r.kept, record)
}

// CapturingLogger returns a logger that keeps every record at level and
// above, and the records it keeps.
func CapturingLogger(level slog.Level) (*slog.Logger, *Records) {
	records := &Records{}
	return slog.New(recorder{records: records, level: level, attrs: map[string]slog.Value{}}), records
}

// recorder is a slog.Handler that keeps records in records. attrs holds the
// attributes WithAttrs added, already keyed, and prefix the groups WithGroup
// opened, each name followed by a dot.
type recorder struct {
	records *Records
	level   slog.Level
	prefix  string
	attrs   map[string]slog.Value
}

// Enabled reports whether level is at the recorder's level or above.
func (h recorder) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

// Handle keeps record with the recorder's attributes and its own.
func (h recorder) Handle(_ context.Context, record slog.Record) error {
	attrs := maps.Clone(h.attrs)
	record.Attrs(func(attr slog.Attr) bool {
		addAttr(attrs, h.prefix, attr)
		return true
	})
	h.records.keep(Record{Level: record.Level, Message: record.Message, Attrs: attrs, logged: record.Time})
	return nil
}

// WithAttrs returns a recorder that adds attrs, inside the groups open, to
// every record.
func (h recorder) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.attrs = maps.Clone(h.attrs)
	for _, attr := range attrs {
		addAttr(h.attrs, h.prefix, attr)
	}
	return h
}

// WithGroup returns a recorder that puts the attributes added after it
// inside the group name. An empty name opens no group.
func (h recorder) WithGroup(name string) slog.Handler {
	if name != "" {
		h.prefix += name + "."
	}
	return h
}

// addAttr adds attr to attrs under prefix, as slog's rules for a handler say:
// its value resolved, an empty attribute dropped, and a group's attributes
// added under the group's key, or under prefix alone when that key is empty.
func addAttr(attrs map[string]slog.Value, prefix string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return
	}
	if attr.Value.Kind() != slog.KindGroup {
		attrs[prefix+attr.Key] = attr.Value
		return
	}
	if attr.Key != "" {
		prefix += attr.Key + "."
	}
	for _, member := range attr.Value.Group() {
		addAttr(attrs, prefix, member)
	}
}
