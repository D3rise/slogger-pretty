package main

import (
	"bytes"
	"strings"
	"testing"
)

const sample = `{"type":"info","name":"info","data":{"code":"application_shutdown_hook_end","message":"onApplicationShutdown ended","context":"SloggerModule"},"module":"my-service","module_name":"local-machine","env":"dev","market":"example","instance":667638,"mask":"masked","date":"2026-11-27T06:50:31.850Z"}`

func TestSlogger(t *testing.T) {
	got, ok := ProcessLine([]byte(sample), Options{UTC: true})
	if !ok {
		t.Fatal("expected emit")
	}
	want := "2026-11-27 06:50:31.850 INFO  [SloggerModule] onApplicationShutdown ended (application_shutdown_hook_end)"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestMeta(t *testing.T) {
	got, _ := ProcessLine([]byte(sample), Options{UTC: true, ShowMeta: true})
	if !strings.HasSuffix(got, " module=my-service module_name=local-machine env=dev market=example instance=667638 mask=masked") {
		t.Fatalf("got %q", got)
	}
}

func TestExtraFieldsAndStack(t *testing.T) {
	line := `{"type":"error","name":"error","data":{"message":"boom","context":"Svc","userId":42,"payload":{"a":1},"note":"two words","stack":"Error: boom\n    at foo (a.js:1:1)"},"date":"2026-11-27T06:50:31.850Z"}`
	got, _ := ProcessLine([]byte(line), Options{UTC: true})
	want := "2026-11-27 06:50:31.850 ERROR [Svc] boom userId=42 payload={\"a\":1} note=\"two words\"\n  stack:\n    Error: boom\n        at foo (a.js:1:1)"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestPassthrough(t *testing.T) {
	cases := []string{
		"plain text line",
		"",
		`{"foo":"bar"}`,
		`{"type":"info","data":{}`,
		`[1,2,3]`,
		`{"type":"info","data":{},"date":"x"} trailing`,
	}
	for _, c := range cases {
		got, ok := ProcessLine([]byte(c), Options{})
		if !ok || got != c {
			t.Errorf("passthrough broken for %q: got %q", c, got)
		}
	}
}

func TestPrefix(t *testing.T) {
	got, _ := ProcessLine([]byte("api-1  | "+sample), Options{UTC: true})
	if !strings.HasPrefix(got, "api-1  | 2026-11-27 06:50:31.850 INFO ") {
		t.Fatalf("got %q", got)
	}
}

func TestLevelFilter(t *testing.T) {
	if _, ok := ProcessLine([]byte(sample), Options{MinLevel: levelRank["warn"]}); ok {
		t.Fatal("info should be filtered at warn")
	}
	if _, ok := ProcessLine([]byte("raw"), Options{MinLevel: levelRank["fatal"]}); !ok {
		t.Fatal("raw lines must always pass")
	}
}

func TestRunPreservesLines(t *testing.T) {
	in := "hello\r\n" + sample + "\nno newline at end"
	var out bytes.Buffer
	if err := run(strings.NewReader(in), &out, Options{UTC: true}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out.String(), "\n")
	if len(lines) != 3 || lines[0] != "hello\r" || lines[2] != "no newline at end" || !strings.Contains(lines[1], "INFO") {
		t.Fatalf("got %q", out.String())
	}
}

func TestIgnoreMetrics(t *testing.T) {
	opt := Options{IgnoreMetrics: true}
	for _, method := range []string{"writeTime", "writeGauge", "writeGaugeDelta", "increment", "decrement", "getStartedTimer.send", "getGroupTimer.finish"} {
		line := `{"type":"debug","name":"statsd","data":{"method":"` + method + `","path":"app.http.time","value":12},"date":"2026-11-27T06:50:31.850Z"}`
		if _, ok := ProcessLine([]byte(line), opt); ok {
			t.Errorf("%s should be ignored", method)
		}
		if _, ok := ProcessLine([]byte(line), Options{}); !ok {
			t.Errorf("%s must be shown without flag", method)
		}
	}
	keep := []string{
		// statsd warning is useful
		`{"type":"warn","name":"statsd","data":{"code":"wrong_value","message":"Wrong metric value","value":"NaN"},"date":"2026-11-27T06:50:31.850Z"}`,
		// "method" field in a non-statsd record
		`{"type":"info","name":"info","data":{"method":"increment","message":"x"},"date":"2026-11-27T06:50:31.850Z"}`,
		sample,
	}
	for _, line := range keep {
		if _, ok := ProcessLine([]byte(line), opt); !ok {
			t.Errorf("must keep %s", line)
		}
	}
}
