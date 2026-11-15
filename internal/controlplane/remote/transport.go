package remote

import (
	"bytes"
	"io"
	"net/http"

	"github.com/Suren878/matrixclaw/internal/core"
)

// inProcess sends a dispatcher's requests straight to the API handler, as the
// caller of the command: its Authorization, role header and host.
type inProcess struct {
	api http.Handler
}

func (t inProcess) RoundTrip(req *http.Request) (*http.Response, error) {
	from, _ := req.Context().Value(callerKey{}).(caller)
	inner := req.Clone(req.Context())
	inner.Host = from.host
	inner.RequestURI = inner.URL.RequestURI()
	setOrDelete(inner.Header, "Authorization", from.authorization)
	setOrDelete(inner.Header, core.RoleHeader, from.role)
	if inner.Body == nil {
		inner.Body = http.NoBody
	}
	recorder := &recorder{header: http.Header{}, status: http.StatusOK}
	t.api.ServeHTTP(recorder, inner)
	return &http.Response{
		Status:        http.StatusText(recorder.status),
		StatusCode:    recorder.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        recorder.header,
		Body:          io.NopCloser(&recorder.body),
		ContentLength: int64(recorder.body.Len()),
		Request:       req,
	}, nil
}

func setOrDelete(header http.Header, key string, value string) {
	if value == "" {
		header.Del(key)
		return
	}
	header.Set(key, value)
}

// recorder keeps one in-process response.
type recorder struct {
	header      http.Header
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = status, true
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.wroteHeader = true
	return r.body.Write(p)
}
