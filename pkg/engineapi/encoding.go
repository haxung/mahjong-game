package engineapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
)

// CanonicalJSON sorts object keys without converting integers to floating point.
func CanonicalJSON(raw json.RawMessage) (json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, &Error{Code: "INVALID_PARAMETERS"}
	}
	return json.Marshal(value)
}
func Digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func NewStateBlob(version string, value any) (StateBlob, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return StateBlob{}, err
	}
	return StateBlob{Version: version, Data: b, Digest: Digest(b)}, nil
}
func (b StateBlob) Valid(version string) bool {
	return b.Version == version && json.Valid(b.Data) && b.Digest == Digest(b.Data)
}
