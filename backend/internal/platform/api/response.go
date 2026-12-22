package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// JSON encodes the body as JSON and writes it to the response with the given status code.
// Logs encoding errors but does not expose them to the client. A nil body
// encodes as "null" for every status except 204; use NoBody for an empty body.
func JSON(ctx context.Context, w http.ResponseWriter, logger logging.Logger, status int, body any) {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Error(ctx, "Failed to encode JSON response",
			logging.Field{Key: "error", Value: err.Error()},
			logging.Field{Key: "status", Value: status},
		)
	}
}

// NoBody writes status with no body and no Content-Type, for endpoints whose
// contract is an empty response rather than a JSON null.
func NoBody(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
}

// ErrorResponse writes an APIError as a JSON response with tracing and logging integration.
// It automatically:
// - Adds error attributes to the current trace span, flagging only 5xx as an error
// - Logs the error with appropriate level based on status code
// - Returns a JSON error response with consistent format
//
// If underlyingErr is provided, it will be logged but NOT exposed to the client for security.
func ErrorResponse(ctx context.Context, w http.ResponseWriter, logger logging.Logger, apiErr *APIError, underlyingErr error) {
	RecordError(ctx, logger, apiErr, underlyingErr)

	// Write the APIError as JSON (will only include code, message, details)
	JSON(ctx, w, logger, apiErr.StatusCode, apiErr)
}

// RecordError adds the error attributes to the current trace span and logs the
// error, as ErrorResponse does, without writing a response. Handlers that
// render errors in their own wire format call it before writing.
func RecordError(ctx context.Context, logger logging.Logger, apiErr *APIError, underlyingErr error) {
	span := trace.SpanFromContext(ctx)

	span.SetAttributes(
		observability.ErrorCodeKey.String(apiErr.Code),
		observability.ErrorMessageKey.String(apiErr.Message),
		semconv.HTTPResponseStatusCode(apiErr.StatusCode),
	)
	if apiErr.StatusCode >= 500 {
		span.SetAttributes(semconv.ErrorTypeKey.String(apiErr.Code))
	}

	if underlyingErr != nil {
		span.RecordError(underlyingErr)
	}

	// Log based on severity
	fields := []logging.Field{
		{Key: "status", Value: apiErr.StatusCode},
		{Key: "code", Value: apiErr.Code},
		{Key: "message", Value: apiErr.Message},
	}
	if underlyingErr != nil {
		fields = append(fields, logging.Field{Key: "error", Value: underlyingErr.Error()})
	}

	if apiErr.StatusCode >= 500 {
		logger.Error(ctx, "Server error", fields...)
	} else {
		logger.Warn(ctx, "Client error", fields...)
	}
}

// DecodeJSON decodes a JSON request body into the destination value.
// Returns true if successful, false if there was an error (error response already written).
func DecodeJSON(ctx context.Context, r *http.Request, w http.ResponseWriter, logger logging.Logger, dest any) bool {
	if err := DecodeCleanBody(r, dest); err != nil {
		ErrorResponse(ctx, w, logger, ClassifyDecodeError(err), err)
		return false
	}
	return true
}

// DecodeBody decodes a JSON request body without writing a response, for
// handlers that render errors in their own wire format. Pair it with
// ClassifyDecodeError. It keeps every character: the gateways pass on what they
// read with it.
func DecodeBody(r *http.Request, dest any) error {
	return json.NewDecoder(r.Body).Decode(dest)
}

// DecodeCleanBody is DecodeBody for what the control plane handles itself: it
// makes the body storable, as DecodeJSON does.
func DecodeCleanBody(r *http.Request, dest any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return json.NewDecoder(bytes.NewReader(StorableJSON(body))).Decode(dest)
}

var replacementEscape = []byte(`\ufffd`)

// StorableJSON changes what the strings of the JSON in data hold and Postgres
// refuses, in text and in JSON: a NUL spelled as \u0000 is removed, and half a
// surrogate pair and bytes that are not UTF-8 become U+FFFD. It works on the
// bytes, so that a part a caller keeps raw is clean too.
func StorableJSON(data []byte) []byte {
	if !utf8.Valid(data) {
		data = bytes.ToValidUTF8(data, []byte("\uFFFD"))
	}
	if !bytes.Contains(data, []byte(`\u`)) {
		return data
	}
	out := make([]byte, 0, len(data))
	inString := false
	for i := 0; i < len(data); {
		if data[i] == '\\' && inString {
			keep, n := storableEscape(data[i:])
			out = append(out, keep...)
			i += n
			continue
		}
		if data[i] == '"' {
			inString = !inString
		}
		out = append(out, data[i])
		i++
	}
	return out
}

// storableEscape returns what stands for the escape at the start of data, and
// how many bytes of data it takes.
func storableEscape(data []byte) (keep []byte, n int) {
	code, ok := escapedRune(data)
	switch {
	case !ok: // Another escape: the escaped character goes with its backslash.
		n = min(2, len(data))
		return data[:n], n
	case code == 0:
		return nil, 6
	case !utf16.IsSurrogate(code):
		return data[:6], 6
	}
	if low, ok := escapedRune(data[6:]); ok && utf16.DecodeRune(code, low) != utf8.RuneError {
		return data[:12], 12
	}
	return replacementEscape, 6
}

// escapedRune reads a \uXXXX escape at the start of data.
func escapedRune(data []byte) (rune, bool) {
	if len(data) < 6 || data[0] != '\\' || data[1] != 'u' {
		return 0, false
	}
	code, err := strconv.ParseUint(string(data[2:6]), 16, 16)
	return rune(code), err == nil
}

// ClassifyDecodeError maps a body decode error to 413 when the body exceeded
// its http.MaxBytesReader limit, and 400 otherwise.
func ClassifyDecodeError(err error) *APIError {
	if tooLarge(err) {
		return payloadTooLarge()
	}
	return BadRequestError(ErrCodeInvalidJSON, "invalid request body", map[string]any{"details": err.Error()})
}

// ClassifyReadError is ClassifyDecodeError for a body read with io.ReadAll
// before it is unmarshalled.
func ClassifyReadError(err error) *APIError {
	if tooLarge(err) {
		return payloadTooLarge()
	}
	return BadRequestError("invalid_request", "failed to read request body", nil)
}

func tooLarge(err error) bool {
	_, ok := errors.AsType[*http.MaxBytesError](err)
	return ok
}

func payloadTooLarge() *APIError {
	return PayloadTooLargeError(ErrCodePayloadTooLarge, "request body too large", nil)
}
