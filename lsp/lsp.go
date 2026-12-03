// Package lsp is the editor surface of the contract: a server over one
// workspace, reachable in process through Serve.
package lsp

import (
	"context"
	"io"

	"github.com/concertalis/libretto"
	internallsp "github.com/concertalis/libretto/internal/lsp"
)

// Server answers Language Server Protocol requests for one workspace.
type Server struct {
	inner *internallsp.Server
}

// New builds a server over one workspace. Each connection gets its own Server;
// compiled metadata is immutable and may be shared once the compiler caches.
func New(workspace libretto.Workspace) *Server {
	return &Server{inner: internallsp.New(workspace)}
}

// Serve speaks LSP over the streams and returns when the client disconnects or
// ctx is done. It is the same server `libretto lsp` runs on stdio.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	return s.inner.Serve(ctx, r, w)
}
