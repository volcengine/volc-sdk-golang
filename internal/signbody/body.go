// Package signbody carries a precomputed request body digest inside the SDK.
// The internal import path means only packages in this module can construct it.
package signbody

import "io"

// Body wraps the original request body and its lowercase hex SHA-256 digest.
type Body struct {
	io.ReadCloser
	SHA256 string
}

// New returns a Body backed by body with the complete payload's SHA-256 digest.
func New(body io.ReadCloser, sha256 string) *Body {
	return &Body{ReadCloser: body, SHA256: sha256}
}
