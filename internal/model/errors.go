package model

import "fmt"

// APIError is the unified error response body used by all endpoints.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details"`
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.Details == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Details)
}

// NewAPIError builds an APIError with a code, message and detail.
func NewAPIError(code, message, details string) *APIError {
	return &APIError{Code: code, Message: message, Details: details}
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

func DeviceNotFound(detail string) *APIError {
	return NewAPIError(CodeDeviceNotFound, "device not found", detail)
}

func InvalidQuery(detail string) *APIError {
	return NewAPIError(CodeInvalidQuery, "invalid query parameter", detail)
}

func Internal(detail string) *APIError {
	return NewAPIError(CodeInternal, "internal error", detail)
}
