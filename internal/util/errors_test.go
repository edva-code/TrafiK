package util

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

// Every error a client can get back has an HTTP status and a fixed code.
// This checks each constructor gives the right pair.
func TestErrorConstructors(t *testing.T) {
	tests := []struct {
		err    *Error
		status int
		code   string
	}{
		{ErrQuerySyntax(18, "unexpected ')'"), http.StatusBadRequest, "QUERY_SYNTAX"},
		{ErrInvalidJSON("trailing data"), http.StatusBadRequest, "INVALID_JSON"},
		{ErrMissingKey("id"), http.StatusBadRequest, "MISSING_KEY"},
		{ErrInvalidKey("key must be a string or a whole number"), http.StatusBadRequest, "INVALID_KEY"},
		{ErrInvalidName("name too long"), http.StatusBadRequest, "INVALID_NAME"},
		{ErrMissingQuery(), http.StatusBadRequest, "MISSING_QUERY"},
		{ErrInvalidParameter("limit must be 1 to 10000"), http.StatusBadRequest, "INVALID_PARAMETER"},
		{ErrNoCollection("people"), http.StatusNotFound, "NO_COLLECTION"},
		{ErrNoRecord("42"), http.StatusNotFound, "NO_RECORD"},
		{ErrNotFound("/people/x"), http.StatusNotFound, "NOT_FOUND"},
		{ErrMethodNotAllowed("PATCH"), http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		{ErrDuplicateKey("42"), http.StatusConflict, "DUPLICATE_KEY"},
		{ErrAlreadyExists("collection people"), http.StatusConflict, "ALREADY_EXISTS"},
		{ErrRecordTooLarge("record is 5000 bytes, max 4070"), http.StatusRequestEntityTooLarge, "RECORD_TOO_LARGE"},
		{ErrUnsupportedMediaType("text/plain"), http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE"},
		{ErrInternal("something broke"), http.StatusInternalServerError, "INTERNAL"},
		{ErrCorrupt("page 7 has a bad checksum"), http.StatusInternalServerError, "INTERNAL"},
		{ErrNotImplemented("secondary indexes"), http.StatusNotImplemented, "NOT_IMPLEMENTED"},
		{ErrRecovering(), http.StatusServiceUnavailable, "RECOVERING"},
		{ErrLimitReached("too many collections"), http.StatusInsufficientStorage, "LIMIT_REACHED"},
	}
	for _, tt := range tests {
		if tt.err.Status != tt.status || tt.err.Code != tt.code {
			t.Errorf("%s: got %d %s, want %d %s", tt.code, tt.err.Status, tt.err.Code, tt.status, tt.code)
		}
		if tt.err.Msg == "" {
			t.Errorf("%s: message is empty", tt.code)
		}

		// Lower layers often wrap errors with extra context. The API must
		// still be able to dig our error back out.
		wrapped := fmt.Errorf("while inserting: %w", tt.err)
		got, ok := errors.AsType[*Error](wrapped)
		if !ok || got != tt.err {
			t.Errorf("%s: errors.AsType could not find the error through a wrap", tt.code)
		}
	}
}

func TestQuerySyntaxMessage(t *testing.T) {
	err := ErrQuerySyntax(18, "unexpected ')'")
	if want := "unexpected ')' at position 18"; err.Msg != want {
		t.Errorf("Msg = %q, want %q", err.Msg, want)
	}
	if want := "QUERY_SYNTAX: unexpected ')' at position 18"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}
