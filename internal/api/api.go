package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/util"
)

type API struct {
	db        *engine.DB
	log       *slog.Logger
	startedAt time.Time
}

// New registers the HTTP routes and returns the handler for the API.
func New(db *engine.DB, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	a := &API{db: db, log: log, startedAt: time.Now()}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("GET /stats", a.stats)
	mux.HandleFunc("POST /collections", a.createCollection)
	mux.HandleFunc("GET /collections", a.listCollections)
	mux.HandleFunc("DELETE /collections/{name}", a.dropCollection)
	mux.HandleFunc("GET /collections/{name}/indexes", a.listIndexes)
	mux.HandleFunc("POST /collections/{name}/indexes", a.createIndex)
	mux.HandleFunc("DELETE /collections/{name}/indexes/{field}", a.dropIndex)
	mux.HandleFunc("POST /{collection}", a.insertRecord)
	mux.HandleFunc("GET /{collection}", a.queryRecords)
	mux.HandleFunc("PUT /{collection}", a.replaceRecord)
	mux.HandleFunc("DELETE /{collection}", a.deleteRecords)
	mux.HandleFunc("/", a.routeFallback)

	var handler http.Handler = a.rewriteMethodNotAllowed(mux)
	handler = a.strictURLParams(handler)
	handler = a.limitBody(handler)
	handler = a.readyGate(handler)
	handler = a.recoverPanics(handler)
	return a.requestLog(handler)
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	ready := a.db != nil && a.db.Ready()
	status := "recovering"
	if ready {
		status = "ok"
	}
	a.respondJSON(w, http.StatusOK, struct {
		Status        string  `json:"status"`
		Ready         bool    `json:"ready"`
		UptimeSeconds float64 `json:"uptimeSeconds"`
	}{
		Status:        status,
		Ready:         ready,
		UptimeSeconds: time.Since(a.startedAt).Seconds(),
	})
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	stats, err := a.db.Stats(r.Context())
	if err != nil {
		a.respondError(w, err)
		return
	}
	collections := make([]collectionStatsResponse, 0, len(stats.Collections))
	for _, c := range stats.Collections {
		item := collectionStatsResponse{
			Name:       c.Name,
			Records:    c.Records,
			Pages:      c.Pages,
			Tombstones: c.Tombstones,
			LoadFactor: c.LoadFactor,
		}
		if c.LoadFactor > 0.8 {
			item.Warning = "load factor exceeds 0.8"
		}
		collections = append(collections, item)
	}
	a.respondJSON(w, http.StatusOK, statsResponse{
		PageSize:          stats.PageSize,
		PageCount:         stats.PageCount,
		CheckpointPending: stats.CheckpointPending,
		Collections:       collections,
		ReadersActive:     stats.ReadersActive,
		ReadersMax:        stats.ReadersMax,
	})
}

type statsResponse struct {
	PageSize          uint32                    `json:"pageSize"`
	PageCount         uint32                    `json:"pageCount"`
	CheckpointPending bool                      `json:"checkpointPending"`
	Collections       []collectionStatsResponse `json:"collections"`
	ReadersActive     int64                     `json:"readersActive"`
	ReadersMax        int64                     `json:"readersMax"`
}

type collectionStatsResponse struct {
	Name       string  `json:"name"`
	Records    uint64  `json:"records"`
	Pages      uint64  `json:"pages"`
	Tombstones uint64  `json:"tombstones"`
	LoadFactor float64 `json:"loadFactor"`
	Warning    string  `json:"warning,omitempty"`
}

func (a *API) routeFallback(w http.ResponseWriter, r *http.Request) {
	if methods, ok := methodsForPath(r.URL.Path); ok {
		for _, method := range methods {
			if r.Method == method {
				a.respondError(w, util.ErrNotFound(r.URL.Path))
				return
			}
		}
		w.Header().Set("Allow", strings.Join(methods, ", "))
		a.respondError(w, util.ErrMethodNotAllowed(r.Method))
		return
	}
	a.respondError(w, util.ErrNotFound(r.URL.Path))
}

func methodsForPath(path string) ([]string, bool) {
	if path != "/" && strings.HasSuffix(path, "/") {
		return nil, false
	}
	parts := pathParts(path)
	if len(parts) == 1 {
		switch parts[0] {
		case "health", "stats":
			return []string{http.MethodGet, http.MethodHead}, true
		case "collections":
			return []string{http.MethodGet, http.MethodHead, http.MethodPost}, true
		default:
			return []string{
				http.MethodGet,
				http.MethodHead,
				http.MethodPost,
				http.MethodPut,
				http.MethodDelete,
			}, true
		}
	}
	if len(parts) == 2 && parts[0] == "collections" {
		return []string{http.MethodDelete}, true
	}
	if len(parts) == 3 && parts[0] == "collections" && parts[2] == "indexes" {
		return []string{http.MethodGet, http.MethodHead, http.MethodPost}, true
	}
	if len(parts) == 4 && parts[0] == "collections" && parts[2] == "indexes" {
		return []string{http.MethodDelete}, true
	}
	return nil, false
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
