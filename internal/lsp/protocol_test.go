package lsp

import (
	"bufio"
	"strconv"
	"strings"
	"testing"
)

const wantMessageLimit = 64 << 20

// headerOnly frames a Content-Length with no body, so a read that gets past the
// size check fails on the missing body rather than by allocating it.
func headerOnly(contentLength string) *bufio.Reader {
	return bufio.NewReader(strings.NewReader("Content-Length: " + contentLength + "\r\n\r\n"))
}

func TestReadMessageRejectsLengthJustOverLimit(t *testing.T) {
	_, err := readMessage(headerOnly(strconv.Itoa(wantMessageLimit + 1)))
	if err == nil {
		t.Fatal("readMessage accepted a message one byte over the limit")
	}
	if !strings.Contains(err.Error(), "64 MiB") || !strings.Contains(err.Error(), strconv.Itoa(wantMessageLimit)) {
		t.Fatalf("error %q does not name the %d-byte (64 MiB) limit", err, wantMessageLimit)
	}
}

func TestReadMessageRejectsVeryLargeLength(t *testing.T) {
	_, err := readMessage(headerOnly(strconv.Itoa(1 << 62)))
	if err == nil {
		t.Fatal("readMessage accepted a very large Content-Length")
	}
	if !strings.Contains(err.Error(), "64 MiB") || !strings.Contains(err.Error(), strconv.Itoa(wantMessageLimit)) {
		t.Fatalf("error %q does not name the %d-byte (64 MiB) limit", err, wantMessageLimit)
	}
}

func TestReadMessageRejectsNegativeLength(t *testing.T) {
	_, err := readMessage(headerOnly("-1"))
	if err == nil {
		t.Fatal("readMessage accepted a negative Content-Length")
	}
	if !strings.Contains(err.Error(), "negative") {
		t.Fatalf("error %q does not report a negative Content-Length", err)
	}
}
