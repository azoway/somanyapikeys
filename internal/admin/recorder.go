package admin

import (
	"bytes"
	"net/http"
)

// responseBuffer captures a handler response in memory so admin chat can wrap
// a non-streaming /v1 reply in its own envelope. Purpose-built so the serving
// path does not depend on net/http/httptest.
type responseBuffer struct {
	Code   int
	Body   bytes.Buffer
	header http.Header
}

func newResponseBuffer() *responseBuffer {
	return &responseBuffer{Code: http.StatusOK, header: http.Header{}}
}

func (b *responseBuffer) Header() http.Header { return b.header }

func (b *responseBuffer) WriteHeader(code int) {
	if b.Code == 0 || b.Code == http.StatusOK {
		b.Code = code
	}
}

func (b *responseBuffer) Write(p []byte) (int, error) { return b.Body.Write(p) }

// Flush satisfies http.Flusher: the proxy flushes after writes, and a buffer
// has nothing to push, but the interface assertion must succeed.
func (b *responseBuffer) Flush() {}
