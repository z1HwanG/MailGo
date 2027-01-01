package webapi

import (
	"net/http"
	"time"
)

// HTTP timeout policy of the embedded Webmail and admin server.
//
// The server level budgets apply to ordinary API and UI traffic, so a stalled
// request body or an idle keep-alive connection cannot hold server resources
// forever. The per route budgets keep the long attachment and backup
// transfers working: Go measures ReadTimeout from the moment it starts reading
// a request and WriteTimeout from the moment it finishes reading the request
// headers, so one global value would cut off a large upload or a long
// download.
const (
	// ServerReadHeaderTimeout bounds the time spent reading request headers.
	ServerReadHeaderTimeout = 10 * time.Second
	// ServerReadTimeout bounds reading a complete request, body included.
	ServerReadTimeout = 2 * time.Minute
	// ServerWriteTimeout bounds handler work plus the response of a request.
	ServerWriteTimeout = 2 * time.Minute
	// ServerIdleTimeout bounds how long an idle keep-alive connection is kept.
	ServerIdleTimeout = 60 * time.Second
	// UploadReadTimeout bounds how long an authenticated attachment upload may
	// take to arrive, counted from the moment its deadline is applied.
	UploadReadTimeout = 10 * time.Minute
	// UploadWriteTimeout gives handler processing plus the response the same
	// upload transfer budget and a normal processing margin after the body.
	UploadWriteTimeout = UploadReadTimeout + 2*time.Minute
	// StreamWriteIdleTimeout is the write budget of a streaming download. It is
	// renewed on every write, so a progressing transfer is not cut off by a
	// total transfer time limit while a stalled transfer still times out.
	StreamWriteIdleTimeout = 60 * time.Second
	// BackupWriteTimeout bounds the long running backup create, verify and
	// restore requests, which answer with a single JSON document.
	BackupWriteTimeout = 30 * time.Minute
)

// NewHTTPServer builds the HTTP server with the server level timeout policy.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: ServerReadHeaderTimeout,
		ReadTimeout:       ServerReadTimeout,
		WriteTimeout:      ServerWriteTimeout,
		IdleTimeout:       ServerIdleTimeout,
	}
}

// deadlinePolicy is the connection deadline budget of a request.
type deadlinePolicy struct {
	read  time.Duration
	write time.Duration
	// renewWrite renews the write deadline on every write instead of applying
	// one absolute deadline to the whole response.
	renewWrite bool
}

// withBackupDeadlines gives a long running backup request a wide write budget.
func withBackupDeadlines(next http.HandlerFunc) http.HandlerFunc {
	return withDeadlines(next, deadlinePolicy{write: BackupWriteTimeout})
}

// withStreamDeadlines gives a streamed download a write budget that is renewed
// while the transfer progresses.
func withStreamDeadlines(next http.HandlerFunc) http.HandlerFunc {
	return withDeadlines(next, deadlinePolicy{write: StreamWriteIdleTimeout, renewWrite: true})
}

// applyUploadDeadlines gives an authenticated attachment upload its own read
// and write budget.
func applyUploadDeadlines(w http.ResponseWriter, r *http.Request) {
	applyDeadlinePolicy(w, r, deadlinePolicy{read: UploadReadTimeout, write: UploadWriteTimeout})
}

// applyStreamDeadlines gives a streamed download a write budget that is renewed
// while the transfer progresses and returns the writer to stream with.
func applyStreamDeadlines(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	return applyDeadlinePolicy(w, r, deadlinePolicy{write: StreamWriteIdleTimeout, renewWrite: true})
}

// withDeadlines applies the deadline budget of policy to the wrapped handler.
func withDeadlines(next http.HandlerFunc, policy deadlinePolicy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(applyDeadlinePolicy(w, r, policy), r)
	}
}

// applyDeadlinePolicy applies the deadline budget of policy to the request.
//
// The deadlines are applied to the underlying connection through
// http.ResponseController. Writers that do not support connection deadlines,
// such as the response recorder used in tests, are supported as well: the
// unsupported error is ignored and the response is served unchanged.
func applyDeadlinePolicy(w http.ResponseWriter, r *http.Request, policy deadlinePolicy) http.ResponseWriter {
	controller := http.NewResponseController(w)
	if policy.read > 0 {
		_ = controller.SetReadDeadline(time.Now().Add(policy.read))
	}
	if policy.write > 0 {
		_ = controller.SetWriteDeadline(time.Now().Add(policy.write))
	}
	if policy.renewWrite {
		return &renewingWriter{ResponseWriter: w, budget: policy.write}
	}
	return w
}

// renewingWriter renews the connection write deadline before every write, so
// a long streaming download is not cut off by a total transfer time limit.
type renewingWriter struct {
	http.ResponseWriter
	budget time.Duration
}

// Write renews the write deadline and then writes the payload.
func (w *renewingWriter) Write(p []byte) (int, error) {
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(w.budget))
	return w.ResponseWriter.Write(p)
}

// Unwrap exposes the wrapped writer so http.ResponseController can reach the
// underlying connection writer. Optional response writer interfaces are not
// forwarded automatically and must be checked separately if they are needed.
func (w *renewingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
