package util

import (
	"fmt"
	"net/http"
)

// Error is an error we send back to the client. It carries the HTTP status,
// a fixed code a program can check (like "DUPLICATE_KEY"), and a message
// for a person to read. Any other kind of error that reaches the API is
// treated as 500 INTERNAL.
type Error struct {
	Status int
	Code   string
	Msg    string
}

func (e *Error) Error() string {
	return e.Code + ": " + e.Msg
}

func newError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Msg: msg}
}

// 400: the request itself is wrong.

func ErrQuerySyntax(pos int, msg string) *Error {
	return newError(http.StatusBadRequest, "QUERY_SYNTAX", fmt.Sprintf("%s at position %d", msg, pos))
}

func ErrInvalidJSON(msg string) *Error {
	return newError(http.StatusBadRequest, "INVALID_JSON", msg)
}

func ErrMissingKey(field string) *Error {
	return newError(http.StatusBadRequest, "MISSING_KEY", fmt.Sprintf("the record has no %q field", field))
}

func ErrInvalidKey(msg string) *Error {
	return newError(http.StatusBadRequest, "INVALID_KEY", msg)
}

func ErrInvalidName(msg string) *Error {
	return newError(http.StatusBadRequest, "INVALID_NAME", msg)
}

func ErrMissingQuery() *Error {
	return newError(http.StatusBadRequest, "MISSING_QUERY", "DELETE needs a query; to empty a collection, drop it")
}

// ErrInvalidParameter is for a bad limit, offset or bucketCount.
// The code name isn't settled with the team yet.
func ErrInvalidParameter(msg string) *Error {
	return newError(http.StatusBadRequest, "INVALID_PARAMETER", msg)
}

// 404: the thing asked for isn't there.

func ErrNoCollection(name string) *Error {
	return newError(http.StatusNotFound, "NO_COLLECTION", fmt.Sprintf("collection %q does not exist", name))
}

func ErrNoRecord(key string) *Error {
	return newError(http.StatusNotFound, "NO_RECORD", fmt.Sprintf("no record with key %q", key))
}

// ErrNotFound is for a URL that matches no route. Code name not settled yet.
func ErrNotFound(path string) *Error {
	return newError(http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("no such path %q", path))
}

// 405, 409, 413, 415: right path, but the request can't be done.

func ErrMethodNotAllowed(method string) *Error {
	return newError(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", fmt.Sprintf("%s is not allowed here", method))
}

func ErrDuplicateKey(key string) *Error {
	return newError(http.StatusConflict, "DUPLICATE_KEY", fmt.Sprintf("a record with key %q already exists", key))
}

func ErrAlreadyExists(what string) *Error {
	return newError(http.StatusConflict, "ALREADY_EXISTS", what+" already exists")
}

func ErrRecordTooLarge(msg string) *Error {
	return newError(http.StatusRequestEntityTooLarge, "RECORD_TOO_LARGE", msg)
}

// ErrUnsupportedMediaType is for a body that isn't JSON. The spec gives
// only the status (415), so the code name isn't settled with the team yet.
func ErrUnsupportedMediaType(got string) *Error {
	return newError(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE",
		fmt.Sprintf("body must be application/json, got %q", got))
}

// 5xx: something went wrong on our side.

func ErrInternal(msg string) *Error {
	return newError(http.StatusInternalServerError, "INTERNAL", msg)
}

// ErrCorrupt is for data on disk that fails a check, like a bad checksum.
// The client just sees a 500; the message says what was wrong.
func ErrCorrupt(msg string) *Error {
	return newError(http.StatusInternalServerError, "INTERNAL", "corrupt database: "+msg)
}

// ErrNotImplemented is for the index endpoints we don't build (secondary
// indexes are out of scope). Code name not settled yet.
func ErrNotImplemented(what string) *Error {
	return newError(http.StatusNotImplemented, "NOT_IMPLEMENTED", what+" is not implemented")
}

func ErrRecovering() *Error {
	return newError(http.StatusServiceUnavailable, "RECOVERING", "the database is still recovering, try again shortly")
}

func ErrLimitReached(msg string) *Error {
	return newError(http.StatusInsufficientStorage, "LIMIT_REACHED", msg)
}
