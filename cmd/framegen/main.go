// Command framegen is a small CLI used by device access engineers to produce
// well-formed JSON or binary telemetry frames with a correct CRC-32 checksum.
// It is intentionally a thin utility so engineers can exercise the ingest
// endpoint without hand-computing checksums.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"edgetelemetry/internal/parser"
)

func main() {
	var (
		deviceType = flag.String("type", "temp_sensor_v1", "device type")
		deviceID   = flag.String("id", "dev-001", "device id")
		seqNo      = flag.Uint("seq", 1, "sequence number")
		timestamp  = flag.Int64("ts", 0, "timestamp in epoch milliseconds (0 = now)")
		format     = flag.String("format", "json", "output format: json or binary")
		fields     = flag.String("fields", "temperature=95", "comma separated key=value fields")
	)
	flag.Parse()

	ts := *timestamp
	if ts == 0 {
		ts = time.Now().UnixMilli()
	}
	fieldMap := parseFields(*fields)

	var (
		out []byte
		err error
	)
	switch *format {
	case "json":
		out, err = parser.EncodeFrameJSON(*deviceType, *deviceID, uint32(*seqNo), ts, fieldMap)
	case "binary":
		out, err = parser.EncodeFrameBinary(*deviceType, *deviceID, uint32(*seqNo), ts, fieldMap)
	default:
		fmt.Fprintf(os.Stderr, "unsupported format %q\n", *format)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Newline only for the JSON format so shell pipelines terminate cleanly.
	if *format == "json" {
		fmt.Fprintln(os.Stdout)
	}
}

func parseFields(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		out[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
	}
	return out
}
