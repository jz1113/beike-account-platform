// Package apperrors defines application failures independently of HTTP status.
package apperrors

type Code string

const (
	InvalidInput Code = "invalid_input"
	Unauthorized Code = "unauthorized"
	Forbidden    Code = "forbidden"
	NotFound     Code = "not_found"
	Conflict     Code = "conflict"
	Unavailable  Code = "unavailable"
	RateLimited  Code = "rate_limited"
	Upstream     Code = "upstream_error"
	Internal     Code = "internal_error"
)

// Error.Message is safe for clients; Cause is retained for errors.Is/As, never
// implicitly serialized. Transport adapters preserve their existing envelopes.
type Error struct {
	Code          Code
	Message       string
	Cause         error
	RetryAfterSec int
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Cause }
