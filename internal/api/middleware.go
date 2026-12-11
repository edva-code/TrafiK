package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/edva-code/TrafiK/internal/util"
)

// body limit
const maxRequestBody = 256 << 10

func (a *API) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				a.log.Error("panic serving request", "panic", recovered, "stack", string(debug.Stack()))
				if recorder, ok := w.(*statusWriter); !ok || !recorder.wroteHeader {
					a.respondError(w, util.ErrInternal("internal server error"))
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (a *API) readyGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" && (a.db == nil || !a.db.Ready()) {
			a.respondError(w, util.ErrRecovering())
			return
		}
		next.ServeHTTP(w, r)
	})
}

type requestLogFields struct {
	plan    string
	matched int
}

type requestLogKey struct{}

func setRequestLogFields(r *http.Request, plan string, matched int) {
	if fields, ok := r.Context().Value(requestLogKey{}).(*requestLogFields); ok {
		fields.plan = plan
		fields.matched = matched
	}
}

func (a *API) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		fields := &requestLogFields{}
		ctx := context.WithValue(r.Context(), requestLogKey{}, fields)
		r = r.WithContext(ctx)
		recorder := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			a.log.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"collection", requestCollection(r),
				"plan", fields.plan,
				"matched", fields.matched,
				"status", recorder.status,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		}()
		next.ServeHTTP(recorder, r)
	})
}

func requestCollection(r *http.Request) string {
	if collection := r.PathValue("collection"); collection != "" {
		return collection
	}
	if name := r.PathValue("name"); name != "" {
		return name
	}
	parts := pathParts(r.URL.Path)
	if len(parts) == 1 && parts[0] != "health" && parts[0] != "stats" && parts[0] != "collections" {
		return parts[0]
	}
	if len(parts) > 1 && parts[0] == "collections" {
		return parts[1]
	}
	return ""
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (a *API) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}

		limitWriter := w
		if recorder, ok := w.(*statusWriter); ok {
			limitWriter = recorder.Unwrap()
		}
		body, err := io.ReadAll(http.MaxBytesReader(limitWriter, r.Body, maxRequestBody))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				a.respondError(w, util.ErrRecordTooLarge("request body exceeds 256 KiB"))
				return
			}
			a.log.Error("read request body", "err", err)
			a.respondError(w, util.ErrInternal("could not read request body"))
			return
		}
		// buffer and restore the bounded body so oversized requests fail even
		// when a handler does not read its body.
		r.Body = io.NopCloser(bytes.NewReader(body))
		if len(body) > 0 {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				a.respondError(w, util.ErrUnsupportedMediaType(r.Header.Get("Content-Type")))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) strictURLParams(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowed, knownRoute := queryParamsFor(r)
		if !knownRoute || r.URL.RawQuery == "" {
			next.ServeHTTP(w, r)
			return
		}

		params, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			a.respondError(w, util.ErrInvalidParameter("invalid URL query string"))
			return
		}
		for name, values := range params {
			if _, ok := allowed[name]; !ok {
				a.respondError(w, util.ErrInvalidParameter("unknown URL parameter "+name))
				return
			}
			if len(values) != 1 {
				a.respondError(w, util.ErrInvalidParameter("URL parameter "+name+" must appear once"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func queryParamsFor(r *http.Request) (map[string]struct{}, bool) {
	parts := pathParts(r.URL.Path)
	if len(parts) == 1 {
		switch parts[0] {
		case "health", "stats":
			return nil, r.Method == http.MethodGet
		case "collections":
			return nil, r.Method == http.MethodGet || r.Method == http.MethodPost
		default:
			switch r.Method {
			case http.MethodGet:
				return setOf("query", "limit", "offset"), true
			case http.MethodDelete:
				return setOf("query"), true
			case http.MethodPost, http.MethodPut:
				return nil, true
			default:
				return nil, false
			}
		}
	}
	if len(parts) == 2 && parts[0] == "collections" {
		return nil, r.Method == http.MethodDelete
	}
	if len(parts) == 3 && parts[0] == "collections" && parts[2] == "indexes" {
		return nil, r.Method == http.MethodGet || r.Method == http.MethodPost
	}
	if len(parts) == 4 && parts[0] == "collections" && parts[2] == "indexes" {
		return nil, r.Method == http.MethodDelete
	}
	return nil, false
}

func setOf(names ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

func pathParts(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}
