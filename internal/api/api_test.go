package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/util"
)

// T-API-10: unknown paths use JSON error envelope.
func TestUnknownPathIsJSONNotFound(t *testing.T) {
	res := httptest.NewRecorder()
	New(newTestDB(t, true), nil).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/people/42", nil))

	if res.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNotFound)
	}
	assertJSONError(t, res, "NOT_FOUND")
}

// T-API-10: wrong methods use a JSON 405 and keep Allow.
func TestWrongMethodIsJSONAndKeepsAllow(t *testing.T) {
	res := httptest.NewRecorder()
	New(newTestDB(t, true), nil).ServeHTTP(res, httptest.NewRequest(http.MethodPatch, "/people", nil))

	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusMethodNotAllowed)
	}
	assertJSONError(t, res, "METHOD_NOT_ALLOWED")
	if allow := res.Header().Get("Allow"); allow == "" || !strings.Contains(allow, "GET") {
		t.Fatalf("Allow = %q, want allowed methods including GET", allow)
	}
}

// T-API-01: every registered route has a handler.
func TestRouteStubIsRegistered(t *testing.T) {
	res := httptest.NewRecorder()
	New(newTestDB(t, true), nil).ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/people", nil))

	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNotImplemented)
	}
	assertJSONError(t, res, "NOT_IMPLEMENTED")
}

// T-API-01: collection and primary-index routes uses success envelopes.
func TestCollectionRoutes(t *testing.T) {
	handler := New(newTestDB(t, true), nil)

	res := request(handler, http.MethodPost, "/collections", `{"name":"people","primaryField":"id","bucketCount":1}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", res.Code, http.StatusCreated, res.Body)
	}
	var created struct {
		Created    int `json:"created"`
		Collection struct {
			Name         string `json:"name"`
			PrimaryField string `json:"primaryField"`
			BucketCount  uint32 `json:"bucketCount"`
			RecordCount  uint64 `json:"recordCount"`
		} `json:"collection"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Created != 1 || created.Collection.Name != "people" ||
		created.Collection.PrimaryField != "id" || created.Collection.BucketCount != 1 ||
		created.Collection.RecordCount != 0 {
		t.Fatalf("create response = %+v", created)
	}

	res = request(handler, http.MethodGet, "/collections", "")
	if res.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d: %s", res.Code, http.StatusOK, res.Body)
	}
	var listed struct {
		Collections []struct {
			Name string `json:"name"`
		} `json:"collections"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Collections) != 1 || listed.Collections[0].Name != "people" {
		t.Fatalf("list response = %+v", listed)
	}

	res = request(handler, http.MethodGet, "/collections/people/indexes", "")
	var indexes struct {
		Indexes []indexResponse `json:"indexes"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &indexes); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusOK || len(indexes.Indexes) != 1 ||
		indexes.Indexes[0].Field != "id" || !indexes.Indexes[0].IsPrimary {
		t.Fatalf("indexes response status=%d body=%s", res.Code, res.Body)
	}

	res = request(handler, http.MethodPost, "/collections/people/indexes", `{}`)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("create index status = %d, want %d", res.Code, http.StatusNotImplemented)
	}
	assertJSONError(t, res, "NOT_IMPLEMENTED")

	res = request(handler, http.MethodDelete, "/collections/people/indexes/id", "")
	if res.Code != http.StatusBadRequest {
		t.Fatalf("drop primary index status = %d, want %d", res.Code, http.StatusBadRequest)
	}
	assertJSONError(t, res, "INVALID_PARAMETER")

	res = request(handler, http.MethodDelete, "/collections/people/indexes/email", "")
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("drop secondary index status = %d, want %d", res.Code, http.StatusNotImplemented)
	}
	assertJSONError(t, res, "NOT_IMPLEMENTED")

	res = request(handler, http.MethodDelete, "/collections/people", "")
	if res.Code != http.StatusOK || res.Body.String() != `{"deleted":1}` {
		t.Fatalf("drop response status=%d body=%s", res.Code, res.Body)
	}
	res = request(handler, http.MethodGet, "/collections", "")
	if res.Code != http.StatusOK || res.Body.String() != `{"collections":[]}` {
		t.Fatalf("list after drop status=%d body=%s", res.Code, res.Body)
	}
}

// T-API-02: malformed, duplicate, and unknown collection fields are rejected.
func TestCreateCollectionRejectsInvalidJSON(t *testing.T) {
	handler := New(newTestDB(t, true), nil)
	for _, body := range []string{
		`{"name":"people","name":"users"}`,
		`{"name":"people","unknown":true}`,
		`[]`,
		`{"name":"people"} {}`,
	} {
		res := request(handler, http.MethodPost, "/collections", body)
		if res.Code != http.StatusBadRequest {
			t.Errorf("body %q status = %d, want %d", body, res.Code, http.StatusBadRequest)
		}
		assertJSONError(t, res, "INVALID_JSON")
	}
}

// T-API-01: catalog errors keep intended HTTP status and code.
func TestCollectionRouteErrors(t *testing.T) {
	handler := New(newTestDB(t, true), nil)
	tests := []struct {
		method, path, body string
		status             int
		code               string
	}{
		{http.MethodPost, "/collections", `{"name":"people"}`, http.StatusCreated, ""},
		{http.MethodPost, "/collections", `{"name":"people"}`, http.StatusConflict, "ALREADY_EXISTS"},
		{http.MethodDelete, "/collections/missing", "", http.StatusNotFound, "NO_COLLECTION"},
		{http.MethodGet, "/collections/missing/indexes", "", http.StatusNotFound, "NO_COLLECTION"},
		{http.MethodDelete, "/collections/missing/indexes/id", "", http.StatusNotFound, "NO_COLLECTION"},
	}
	for _, tt := range tests {
		res := request(handler, tt.method, tt.path, tt.body)
		if res.Code != tt.status {
			t.Errorf("%s %s status = %d, want %d", tt.method, tt.path, res.Code, tt.status)
		}
		if tt.code != "" {
			assertJSONError(t, res, tt.code)
		}
	}
}

// T-API-02: errors do not expose internal details.
func TestWriteErrorUsesInternalForUnknownErrors(t *testing.T) {
	res := httptest.NewRecorder()
	if err := writeError(res, errors.New("private detail")); err != nil {
		t.Fatal(err)
	}

	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusInternalServerError)
	}
	assertJSONError(t, res, "INTERNAL")
	if strings.Contains(res.Body.String(), "private detail") {
		t.Fatal("response exposed internal error details")
	}
}

// T-API-02: wrapped application errors keep their status and code.
func TestWriteErrorFindsWrappedUtilError(t *testing.T) {
	res := httptest.NewRecorder()
	err := fmt.Errorf("operation failed: %w", util.ErrNoRecord("42"))
	if writeErr := writeError(res, err); writeErr != nil {
		t.Fatal(writeErr)
	}

	if res.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNotFound)
	}
	assertJSONError(t, res, "NO_RECORD")
}

// T-API-07: only health is available before recovery completes
func TestReadyGateAllowsHealth(t *testing.T) {
	handler := New(newTestDB(t, false), nil)

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/people", nil))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusServiceUnavailable)
	}
	assertJSONError(t, res, "RECOVERING")

	res = httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/health", nil))
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("/health status = %d, want route stub status %d", res.Code, http.StatusNotImplemented)
	}
}

// T-API-02: panics are logged and returned as INTERNAL.
func TestRecoverPanicsLogsStackAndReturnsInternal(t *testing.T) {
	var logs bytes.Buffer
	a := &API{log: slog.New(slog.NewTextHandler(&logs, nil))}
	handler := a.requestLog(a.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("test panic")
	})))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusInternalServerError)
	}
	assertJSONError(t, res, "INTERNAL")
	if !strings.Contains(logs.String(), "stack=") || !strings.Contains(logs.String(), "test panic") {
		t.Fatalf("panic log lacks panic or stack: %s", logs.String())
	}
}

// T-API-03: request bodies capped, JSON media types are accepted.
func TestRequestBodyLimitAndMediaType(t *testing.T) {
	handler := New(newTestDB(t, true), nil)

	req := httptest.NewRequest(http.MethodPost, "/people", strings.NewReader(strings.Repeat("x", maxRequestBody)))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("body at limit status = %d, want route stub status %d", res.Code, http.StatusNotImplemented)
	}

	req = httptest.NewRequest(http.MethodPost, "/people", strings.NewReader(strings.Repeat("x", maxRequestBody+1)))
	req.Header.Set("Content-Type", "application/json")
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want %d", res.Code, http.StatusRequestEntityTooLarge)
	}
	assertJSONError(t, res, "RECORD_TOO_LARGE")

	req = httptest.NewRequest(http.MethodPost, "/people", strings.NewReader(`{"id":1}`))
	req.Header.Set("Content-Type", "text/plain")
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong media type status = %d, want %d", res.Code, http.StatusUnsupportedMediaType)
	}
	assertJSONError(t, res, "UNSUPPORTED_MEDIA_TYPE")

	req = httptest.NewRequest(http.MethodPost, "/people", strings.NewReader(`{"id":1}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("JSON media type status = %d, want route stub status %d", res.Code, http.StatusNotImplemented)
	}
}

// T-API-10: unsupported and repeated parameters are rejected before handlers.
func TestStrictURLParams(t *testing.T) {
	handler := New(newTestDB(t, true), nil)
	tests := []struct {
		target string
		method string
		status int
		code   string
	}{
		{"/people?unknown=1", http.MethodGet, http.StatusBadRequest, "INVALID_PARAMETER"},
		{"/people?query=id%3D1&query=id%3D2", http.MethodGet, http.StatusBadRequest, "INVALID_PARAMETER"},
		{"/people?query=id%3D1&limit=1&offset=0", http.MethodGet, http.StatusNotImplemented, "NOT_IMPLEMENTED"},
		{"/people?query=id%3D1&offset=0", http.MethodDelete, http.StatusBadRequest, "INVALID_PARAMETER"},
		{"/people?unknown=1", http.MethodPatch, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		{"/people/42?unknown=1", http.MethodGet, http.StatusNotFound, "NOT_FOUND"},
	}
	for _, tt := range tests {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(tt.method, tt.target, nil))
		if res.Code != tt.status {
			t.Errorf("%s status = %d, want %d", tt.target, res.Code, tt.status)
		}
		assertJSONError(t, res, tt.code)
	}
}

// T-API-05: each request logs its route, plan, match count, status and duration.
func TestRequestLogIncludesRouteAndResponseFields(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	a := &API{log: logger}
	handler := a.requestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setRequestLogFields(r, "primary-index", 12)
		if err := writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true}); err != nil {
			t.Error(err)
		}
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/people", nil))

	line := logs.String()
	for _, field := range []string{
		"method=GET",
		"path=/people",
		"collection=people",
		"plan=primary-index",
		"matched=12",
		"status=202",
		"duration_ms=",
	} {
		if !strings.Contains(line, field) {
			t.Errorf("request log %q does not include %q", line, field)
		}
	}
	if strings.Count(line, "\n") != 1 {
		t.Fatalf("got %d log lines, want 1: %q", strings.Count(line, "\n"), line)
	}
}

func newTestDB(t *testing.T, ready bool) *engine.DB {
	t.Helper()
	db, err := engine.Open(filepath.Join(t.TempDir(), "test.db"), engine.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		if err := db.Recover(context.Background()); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return db
}

func request(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	handler.ServeHTTP(res, req)
	return res
}

func assertJSONError(t *testing.T, res *httptest.ResponseRecorder, wantCode string) {
	t.Helper()
	if got := res.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body.Code != wantCode || body.Message == "" {
		t.Fatalf("response = %#v, want code %q and a message", body, wantCode)
	}
}
