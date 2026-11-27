package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
)

// version is set via -ldflags "-X main.version=..."; otherwise taken from build info (go install ...@vX.Y.Z).
var version = ""

func getVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func main() {
	var (
		noColor    = flag.Bool("no-color", false, "disable colors")
		forceColor = flag.Bool("color", false, "force colors even when stdout is not a terminal")
		showMeta   = flag.Bool("meta", false, "show service metadata (module, module_name, env, market, instance, mask)")
		utc        = flag.Bool("utc", false, "print timestamps in UTC instead of local time")
		ignoreMet  = flag.Bool("ignore-metrics", false, "hide statsd metric-write records (writeTime, writeGauge, increment, decrement, ...)")
		showVer    = flag.Bool("version", false, "print version and exit")
		level      = flag.String("level", "", "minimum level to show: trace|debug|info|warn|error|fatal (non-slogger lines are always shown)")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: <command> | %s [flags]\n\nFlags:\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVer {
		fmt.Println("slogger-pretty", getVersion())
		return
	}

	opt := Options{ShowMeta: *showMeta, UTC: *utc, IgnoreMetrics: *ignoreMet}

	switch {
	case *noColor:
		opt.Color = false
	case *forceColor || os.Getenv("FORCE_COLOR") != "":
		opt.Color = true
	default:
		opt.Color = os.Getenv("NO_COLOR") == "" && isTerminal(os.Stdout)
	}

	if *level != "" {
		r, ok := levelRank[strings.ToLower(*level)]
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown level %q\n", *level)
			os.Exit(2)
		}
		opt.MinLevel = r
	}

	// Ctrl-C delivers SIGINT to the whole pipeline. If we die immediately, the
	// upstream app loses its stdout mid graceful-shutdown and crashes with EPIPE.
	// Ignore SIGINT and keep reading until the app closes the pipe (EOF).
	// Ctrl-\ (SIGQUIT) still terminates us if the upstream never exits.
	signal.Ignore(os.Interrupt)

	if err := run(os.Stdin, os.Stdout, opt); err != nil {
		fmt.Fprintln(os.Stderr, "slogger-pretty:", err)
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer, opt Options) error {
	r := bufio.NewReaderSize(in, 64*1024)
	w := bufio.NewWriterSize(out, 64*1024)
	defer w.Flush()

	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			hadNL := line[len(line)-1] == '\n'
			body := bytes.TrimRight(line, "\r\n")
			switch s, emit, formatted := processLine(body, opt); {
			case !formatted:
				w.Write(line) // not a slogger record: write bytes unchanged
			case emit:
				w.WriteString(s)
				if hadNL {
					w.WriteByte('\n')
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// Flush when no more input is buffered so `tail -f` stays live.
		if r.Buffered() == 0 {
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
}
