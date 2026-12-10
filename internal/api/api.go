package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/util"
)

type API struct {
	db  *engine.DB
	log *slog.Logger
}

// New registers the HTTP routes and returns the handler for the API.
func New(db *engine.DB, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	a := &API{db: db, log: log}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", a.unimplemented)
	mux.HandleFunc("GET /stats", a.unimplemented)
	mux.HandleFunc("POST /collections", a.createCollection)
	mux.HandleFunc("GET /collections", a.listCollections)
	mux.HandleFunc("DELETE /collections/{name}", a.dropCollection)
	mux.HandleFunc("GET /collections/{name}/indexes", a.listIndexes)
	mux.HandleFunc("POST /collections/{name}/indexes", a.createIndex)
	mux.HandleFunc("DELETE /collections/{name}/indexes/{field}", a.dropIndex)
	mux.HandleFunc("POST /{collection}", a.unimplemented)
	mux.HandleFunc("GET /{collection}", a.unimplemented)
	mux.HandleFunc("PUT /{collection}", a.unimplemented)
	mux.HandleFunc("DELETE /{collection}", a.unimplemented)
	mux.HandleFunc("/", a.notFound)

	var handler http.Handler = a.rewriteMethodNotAllowed(mux)
	handler = a.strictURLParams(handler)
	handler = a.limitBody(handler)
	handler = a.readyGate(handler)
	handler = a.recoverPanics(handler)
	return a.requestLog(handler)
}

func (a *API) unimplemented(w http.ResponseWriter, _ *http.Request) {
	a.respondError(w, util.ErrNotImplemented("this endpoint"))
}

func (a *API) notFound(w http.ResponseWriter, r *http.Request) {
	a.respondError(w, util.ErrNotFound(r.URL.Path))
}

func (a *API) rewriteMethodNotAllowed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&methodNotAllowedWriter{
			ResponseWriter: w,
			method:         r.Method,
			log:            a.log,
		}, r)
	})
}

func (a *API) respondError(w http.ResponseWriter, err error) {
	if writeErr := writeError(w, err); writeErr != nil {
		a.log.Error("write API error response", "err", writeErr)
	}
}

type methodNotAllowedWriter struct {
	http.ResponseWriter
	method       string
	log          *slog.Logger
	wroteHeader  bool
	replacedBody bool
}

func (w *methodNotAllowedWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if status != http.StatusMethodNotAllowed {
		w.ResponseWriter.WriteHeader(status)
		return
	}

	w.replacedBody = true
	if err := writeError(w.ResponseWriter, util.ErrMethodNotAllowed(w.method)); err != nil {
		w.log.Error("write API error response", "err", err)
	}
}

func (w *methodNotAllowedWriter) Write(p []byte) (int, error) {
	if w.replacedBody {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}

type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, err error) error {
	appErr, ok := errors.AsType[*util.Error](err)
	if !ok {
		appErr = util.ErrInternal("internal server error")
	}
	return writeJSON(w, appErr.Status, errorResponse{
		Code:    appErr.Code,
		Message: appErr.Msg,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	n, err := w.Write(body)
	if err != nil {
		return err
	}
	if n != len(body) {
		return io.ErrShortWrite
	}
	return nil
}
