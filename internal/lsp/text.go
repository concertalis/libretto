package lsp

import (
	"strings"

	"github.com/concertalis/libretto/source"
)

// lineStart returns the byte offset of a zero-based line.
func lineStart(text string, line int) int {
	if line <= 0 {
		return 0
	}
	offset := 0
	for range line {
		index := strings.IndexByte(text[offset:], '\n')
		if index < 0 {
			return len(text)
		}
		offset += index + 1
	}
	return offset
}

// positionToByte converts an LSP position (UTF-16 code units) to a byte offset.
func positionToByte(text string, pos Position) int {
	start := lineStart(text, pos.Line)
	end := len(text)
	if index := strings.IndexByte(text[start:], '\n'); index >= 0 {
		end = start + index
	}
	units := 0
	for offset, r := range text[start:end] {
		if units >= pos.Character {
			return start + offset
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return end
}

// byteToPosition converts a byte offset to an LSP position.
func byteToPosition(text string, offset int) Position {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	line := 0
	start := 0
	for i := 0; i < offset; i++ {
		if text[i] == '\n' {
			line++
			start = i + 1
		}
	}
	return Position{Line: line, Character: utf16Length(text[start:offset])}
}

// utf16Length counts the UTF-16 code units in a string.
func utf16Length(text string) int {
	units := 0
	for _, r := range text {
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}

// byteColumnOffset converts a source position (1-based line and byte column) to
// a byte offset.
func byteColumnOffset(text string, line, column int) int {
	start := lineStart(text, line-1)
	offset := start + column - 1
	if offset < 0 {
		return 0
	}
	if offset > len(text) {
		return len(text)
	}
	return offset
}

// spanRange converts a source span to an LSP range when it belongs to path.
func spanRange(text string, span source.Span, path string) (Range, bool) {
	if span.File != path {
		return Range{}, false
	}
	start := byteColumnOffset(text, span.Start.Line, span.Start.Column)
	end := byteColumnOffset(text, span.End.Line, span.End.Column)
	return Range{Start: byteToPosition(text, start), End: byteToPosition(text, end)}, true
}

// endPosition returns the position at the end of a document.
func endPosition(text string) Position { return byteToPosition(text, len(text)) }
