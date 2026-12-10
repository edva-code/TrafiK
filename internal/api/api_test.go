package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// T-API-10: unknown paths use JSON error envelope.
func TestUnknownPathIsJSONNotFound(t *testing.T) {
	res := httptest.NewRecorder()
	New(nil, nil).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/people/42", nil))

	if res.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNotFound)
	}
	assertJSONError(t, res, "NOT_FOUND")
}

// T-API-10: wrong methods use a JSON 405 and keep Allow.
func TestWrongMethodIsJSONAndKeepsAllow(t *testing.T) {
	res := httptest.NewRecorder()
	New(nil, nil).ServeHTTP(res, httptest.NewRequest(http.MethodPatch, "/people", nil))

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
	New(nil, nil).ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/collections", nil))

	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNotImplemented)
	}
	assertJSONError(t, res, "NOT_IMPLEMENTED")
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
