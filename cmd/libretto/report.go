package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/concertalis/libretto/diag"
)

// jsonDiagnostic is the wire form of one diagnostic. The schema is versioned per
// command, and every diagnostic carries the stable code the editor surfaces
// share.
type jsonDiagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
}

// toJSONDiagnostics converts a diagnostic list, preserving source order.
func toJSONDiagnostics(list diag.List) []jsonDiagnostic {
	out := make([]jsonDiagnostic, 0, len(list))
	for _, d := range list {
		out = append(out, jsonDiagnostic{
			Code:     string(d.Code),
			Severity: severityName(d.Severity),
			Message:  d.Message,
			File:     d.Span.File,
			Line:     d.Span.Start.Line,
			Column:   d.Span.Start.Column,
		})
	}
	return out
}

// severityName renders a severity for text and JSON output.
func severityName(severity diag.Severity) string {
	switch severity {
	case diag.Error:
		return "error"
	case diag.Warning:
		return "warning"
	case diag.Info:
		return "info"
	default:
		return "unknown"
	}
}

// printDiagnostics writes the text form to stderr so a JSON stream on stdout is
// never corrupted.
func printDiagnostics(w *os.File, list diag.List) {
	for _, d := range list {
		_, _ = fmt.Fprintf(w, "%s: %s %s: %s\n", d.Span.String(), severityName(d.Severity), d.Code, d.Message)
	}
}

// writeJSON writes one indented JSON document to stdout.
func writeJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
