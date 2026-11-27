package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// kv is a JSON object member with preserved order.
type kv struct {
	Key string
	Val json.RawMessage
}

// entry is a parsed nestjs-slogger record.
type entry struct {
	Level   string
	Name    string
	Date    time.Time
	DateRaw string
	Context string
	Message string
	Code    string
	Fields  []kv // remaining data fields
	Meta    []kv // known service metadata (module, env, ...)
	Extra   []kv // unknown top-level fields
}

// Options control rendering.
type Options struct {
	Color    bool
	ShowMeta bool
	UTC      bool
	MinLevel int
	// IgnoreMetrics drops debug records emitted by the statsd metrics client on every metric write.
	IgnoreMetrics bool
}

// metricMethods are values of data.method in records that the statsd metrics client
// emits (name "statsd", type "debug") for each metric write.
var metricMethods = map[string]bool{
	"writeTime":            true,
	"writeGauge":           true,
	"writeGaugeDelta":      true,
	"increment":            true,
	"decrement":            true,
	"getStartedTimer.send": true,
	"getGroupTimer.finish": true,
}

var metaKeys = map[string]bool{
	"module":      true,
	"module_name": true,
	"env":         true,
	"market":      true,
	"instance":    true,
	"mask":        true,
}

var levelRank = map[string]int{
	"trace":   0,
	"verbose": 0,
	"debug":   1,
	"info":    2,
	"log":     2,
	"warn":    3,
	"warning": 3,
	"error":   4,
	"fatal":   5,
}

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiBlue    = "\x1b[34m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
	ansiGray    = "\x1b[90m"
	ansiFatal   = "\x1b[1;97;41m"
)

var errNotObject = errors.New("not a JSON object")

// parseObject decodes a JSON object keeping member order.
func parseObject(raw []byte) ([]kv, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errNotObject
	}
	var out []kv
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errNotObject
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, err
		}
		out = append(out, kv{Key: key, Val: val})
	}
	if _, err := dec.Token(); err != nil { // closing '}'
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data")
	}
	if _, err := dec.Token(); err == nil {
		return nil, errors.New("trailing data")
	}
	return out, nil
}

func asString(v json.RawMessage) (string, bool) {
	var s string
	if len(v) == 0 || v[0] != '"' {
		return "", false
	}
	if err := json.Unmarshal(v, &s); err != nil {
		return "", false
	}
	return s, true
}

// parseEntry returns the record if raw is a nestjs-slogger JSON line.
func parseEntry(raw []byte) (*entry, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' {
		return nil, false
	}
	members, err := parseObject(raw)
	if err != nil {
		return nil, false
	}

	e := &entry{}
	var haveType, haveDate, haveData bool
	var data json.RawMessage

	for _, m := range members {
		switch {
		case m.Key == "type":
			e.Level, haveType = asString(m.Val)
		case m.Key == "name":
			if s, ok := asString(m.Val); ok {
				e.Name = s
			} else {
				e.Extra = append(e.Extra, m)
			}
		case m.Key == "date":
			e.DateRaw, haveDate = asString(m.Val)
		case m.Key == "data":
			data, haveData = m.Val, true
		case metaKeys[m.Key]:
			e.Meta = append(e.Meta, m)
		default:
			e.Extra = append(e.Extra, m)
		}
	}
	if !haveType || !haveDate || !haveData {
		return nil, false
	}
	if t, err := time.Parse(time.RFC3339Nano, e.DateRaw); err == nil {
		e.Date = t
	}

	if len(data) > 0 && data[0] == '{' {
		fields, err := parseObject(data)
		if err != nil {
			return nil, false
		}
		for _, f := range fields {
			s, isStr := asString(f.Val)
			switch {
			case f.Key == "message" && isStr && e.Message == "":
				e.Message = s
			case f.Key == "context" && isStr && e.Context == "":
				e.Context = s
			case f.Key == "code" && isStr && e.Code == "":
				e.Code = s
			default:
				e.Fields = append(e.Fields, f)
			}
		}
	} else if s, ok := asString(data); ok {
		e.Message = s
	} else if string(data) != "null" {
		e.Fields = append(e.Fields, kv{Key: "data", Val: data})
	}
	return e, true
}

type painter struct{ on bool }

func (p painter) paint(code, s string) string {
	if !p.on || s == "" {
		return s
	}
	return code + s + ansiReset
}

func levelStyle(level string) string {
	switch strings.ToLower(level) {
	case "trace", "verbose":
		return ansiGray
	case "debug":
		return ansiBlue
	case "info", "log":
		return ansiGreen
	case "warn", "warning":
		return ansiYellow
	case "error":
		return ansiRed
	case "fatal":
		return ansiFatal
	default:
		return ansiCyan
	}
}

func levelLabel(level string) string {
	l := strings.ToUpper(level)
	switch l {
	case "WARNING":
		l = "WARN"
	case "VERBOSE":
		l = "VERB"
	}
	if len(l) < 5 {
		l += strings.Repeat(" ", 5-len(l))
	}
	return l
}

// renderValue renders a field value; multi-line strings are returned separately.
func renderValue(v json.RawMessage) (inline string, block string) {
	if s, ok := asString(v); ok {
		if strings.Contains(s, "\n") {
			return "", s
		}
		if s == "" || strings.ContainsAny(s, " \t\"=") {
			return strconv.Quote(s), ""
		}
		return s, ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return string(v), ""
	}
	return buf.String(), ""
}

func renderFields(b *strings.Builder, p painter, fields []kv, keyStyle string, blocks *[]kv) {
	for _, f := range fields {
		inline, block := renderValue(f.Val)
		if block != "" {
			*blocks = append(*blocks, kv{Key: f.Key, Val: json.RawMessage(block)})
			continue
		}
		b.WriteByte(' ')
		b.WriteString(p.paint(keyStyle, f.Key+"="))
		b.WriteString(inline)
	}
}

// Render formats an entry as a human-readable (possibly multi-line) string without trailing newline.
func Render(e *entry, opt Options) string {
	p := painter{on: opt.Color}
	var b strings.Builder
	style := levelStyle(e.Level)

	ts := e.DateRaw
	if !e.Date.IsZero() {
		t := e.Date
		if opt.UTC {
			t = t.UTC()
		} else {
			t = t.Local()
		}
		ts = t.Format("2006-01-02 15:04:05.000")
	}
	b.WriteString(p.paint(ansiGray, ts))
	b.WriteByte(' ')
	b.WriteString(p.paint(style, levelLabel(e.Level)))

	if e.Context != "" {
		b.WriteByte(' ')
		b.WriteString(p.paint(ansiYellow, "["+e.Context+"]"))
	}
	if e.Message != "" {
		b.WriteByte(' ')
		msgStyle := ""
		if r, ok := levelRank[strings.ToLower(e.Level)]; ok && r >= 4 {
			msgStyle = ansiRed
		}
		if msgStyle != "" {
			b.WriteString(p.paint(msgStyle, e.Message))
		} else {
			b.WriteString(e.Message)
		}
	}
	if e.Code != "" {
		b.WriteByte(' ')
		b.WriteString(p.paint(ansiMagenta, "("+e.Code+")"))
	}

	var blocks []kv
	renderFields(&b, p, e.Fields, ansiCyan, &blocks)
	if e.Name != "" && !strings.EqualFold(e.Name, e.Level) {
		renderFields(&b, p, []kv{{Key: "name", Val: json.RawMessage(strconv.Quote(e.Name))}}, ansiGray, &blocks)
	}
	renderFields(&b, p, e.Extra, ansiGray, &blocks)
	if opt.ShowMeta {
		var meta strings.Builder
		renderFields(&meta, painter{}, e.Meta, "", &blocks)
		b.WriteString(p.paint(ansiGray, meta.String()))
	}

	for _, bl := range blocks {
		b.WriteByte('\n')
		b.WriteString(p.paint(ansiCyan, "  "+bl.Key+":"))
		for _, line := range strings.Split(strings.TrimRight(string(bl.Val), "\n"), "\n") {
			b.WriteString("\n    ")
			b.WriteString(p.paint(ansiDim, line))
		}
	}
	return b.String()
}

// isMetricRecord reports whether the entry is a statsd metric-write trace.
func isMetricRecord(e *entry) bool {
	if e.Name != "statsd" {
		return false
	}
	for _, f := range e.Fields {
		if f.Key == "method" {
			s, ok := asString(f.Val)
			return ok && metricMethods[s]
		}
	}
	return false
}

// passesLevel reports whether entry level is at or above min. Unknown levels always pass.
func passesLevel(e *entry, min int) bool {
	r, ok := levelRank[strings.ToLower(e.Level)]
	return !ok || r >= min
}

// ProcessLine returns the output for one input line (without newline) and whether to emit it.
func ProcessLine(line []byte, opt Options) (string, bool) {
	s, emit, _ := processLine(line, opt)
	return s, emit
}

// processLine also reports whether the line was recognized as a slogger record.
func processLine(line []byte, opt Options) (out string, emit bool, formatted bool) {
	start := bytes.IndexByte(line, '{')
	if start < 0 {
		return string(line), true, false
	}
	e, ok := parseEntry(line[start:])
	if !ok {
		return string(line), true, false
	}
	if !passesLevel(e, opt.MinLevel) || (opt.IgnoreMetrics && isMetricRecord(e)) {
		return "", false, true
	}
	return fmt.Sprintf("%s%s", line[:start], Render(e, opt)), true, true
}
