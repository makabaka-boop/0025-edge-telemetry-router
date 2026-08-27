package model

import "fmt"

// APIError is the unified error response body used by all endpoints. It may
// carry an optional underlying cause so that callers can inspect the original
// persistence or transport error through errors.Is/errors.As even after it has
// been translated into a domain error.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details"`
	cause   error
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.Details == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Details)
}

// Unwrap exposes the wrapped cause so errors.Is/errors.As can traverse to the
// original persistence or transport error that produced this domain error.
func (e *APIError) Unwrap() error { return e.cause }

// NewAPIError builds an APIError with a code, message and detail.
func NewAPIError(code, message, details string) *APIError {
	return &APIError{Code: code, Message: message, Details: details}
}

// WrapAPIError builds an APIError that carries the supplied cause verbatim in
// its error chain while preserving the documented code/message/details surface.
func WrapAPIError(code, message, details string, cause error) *APIError {
	return &APIError{Code: code, Message: message, Details: details, cause: cause}
}

// Standard constructors for the documented error semantics.
func Malformed(detail string) *APIError {
	return NewAPIError(CodeMalformed, "malformed frame", detail)
}

func UnsupportedDeviceType(detail string) *APIError {
	return NewAPIError(CodeUnsupportedType, "unsupported device type", detail)
}

func DuplicateSequence(detail string) *APIError {
	return NewAPIError(CodeDuplicate, "duplicate sequence", detail)
}

func CRCInvalid(detail string) *APIError {
	return NewAPIError(CodeCRCInvalid, "crc invalid", detail)
}

func TimestampExpired(detail string) *APIError {
	return NewAPIError(CodeTimestampExpired, "timestamp expired", detail)
}

func DeviceIDInvalid(detail string) *APIError {
	return NewAPIError(CodeDeviceIDInvalid, "device id invalid", detail)
}

func SeqNoInvalid(detail string) *APIError {
	return NewAPIError(CodeSeqNoInvalid, "seq no invalid", detail)
}

func StoreWriteFailed(detail string) *APIError {
	return NewAPIError(CodeStoreWriteFailed, "store write failed", detail)
}

// StoreWriteFailedWith builds a store_write_failed APIError that preserves the
// underlying cause in its error chain so callers can detect a closed database
// or other persistence error via errors.Is/errors.As instead of only matching
// the rendered text.
func StoreWriteFailedWith(cause error, detail string) *APIError {
	return WrapAPIError(CodeStoreWriteFailed, "store write failed", detail, cause)
}

func DeviceNotFound(detail string) *APIError {
	return NewAPIError(CodeDeviceNotFound, "device not found", detail)
}

func InvalidQuery(detail string) *APIError {
	return NewAPIError(CodeInvalidQuery, "invalid query parameter", detail)
}

func Internal(detail string) *APIError {
	return NewAPIError(CodeInternal, "internal error", detail)
}
