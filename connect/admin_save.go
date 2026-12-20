package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

// No paths, executable names, shell commands or browser tokens cross the
// privilege boundary. Only an authenticated caller may commit the system file.
type commitRequest struct {
	Revision  string
	Document  []byte
	TrustEdit bool
}

var errAdminInput = errors.New("Ungültiger administrativer Speichervorgang.")

func validateTrustChange(previous, next map[string]certificatePin, edit bool) error {
	added, removed := 0, 0
	for a, p := range previous {
		other, ok := next[a]
		if !ok {
			removed++
		} else if p.DER != other.DER || p.SHA256 != other.SHA256 || !p.ApprovedAt.Equal(other.ApprovedAt) {
			added++
		}
	}
	for a := range next {
		if _, ok := previous[a]; !ok {
			added++
		}
	}
	if !edit && (added != 0 || removed != 0) || added > 2 || removed > 1 || added > 0 && removed > 0 {
		return errAdminInput
	}
	return nil
}
func receiveCommit(path string, in io.Reader, out io.Writer) error {
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	var req commitRequest
	if err != nil || len(raw) > limit || !strictJSON(bytes.NewReader(raw), &req) {
		return errAdminInput
	}
	_, err = commitDocument(path, req)
	switch {
	case errors.Is(err, errConflict):
		_, err = fmt.Fprintln(out, "conflict")
	case err == nil:
		_, err = fmt.Fprintln(out, "ok")
	default:
		return err
	}
	return err
}
