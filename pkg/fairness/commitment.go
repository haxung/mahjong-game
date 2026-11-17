// Package fairness defines portable, domain-separated deal commitments.
package fairness

import (
	"crypto/subtle"
	"encoding/json"
	"errors"

	api "mahjong/pkg/engineapi"
)

const Version = "mahjong/deal-commitment/v1.0.0"

type Context struct {
	Version              string       `json:"version"`
	SessionID            string       `json:"session_id"`
	HandID               string       `json:"hand_id"`
	RequestID            string       `json:"request_id"`
	PreviousRevision     uint64       `json:"previous_revision"`
	Binding              api.Binding  `json:"binding"`
	Seats                []api.SeatID `json:"seats"`
	InitializationDigest string       `json:"initialization_digest"`
	Policy               string       `json:"policy"`
}
type Commitment struct {
	Context Context `json:"context"`
	Hash    string  `json:"hash"`
}
type Material struct {
	Commitment Commitment `json:"commitment"`
	Seed       []byte     `json:"seed"`
	Salt       []byte     `json:"salt"`
}

func New(ctx Context, seed, salt []byte) (Material, error) {
	ctx.Version = Version
	if ctx.SessionID == "" || ctx.HandID == "" || ctx.RequestID == "" || len(seed) == 0 || len(salt) != 32 {
		return Material{}, errors.New("invalid commitment material")
	}
	m := Material{Commitment: Commitment{Context: ctx}, Seed: append([]byte(nil), seed...), Salt: append([]byte(nil), salt...)}
	hash, err := m.hash()
	if err != nil {
		return Material{}, err
	}
	m.Commitment.Hash = hash
	return m, nil
}
func (m Material) hash() (string, error) {
	payload := struct {
		Context Context `json:"context"`
		Seed    []byte  `json:"seed"`
		Salt    []byte  `json:"salt"`
	}{m.Commitment.Context, m.Seed, m.Salt}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	b, err = api.CanonicalJSON(b)
	if err != nil {
		return "", err
	}
	return api.Digest(append([]byte(Version+"\n"), b...)), nil
}

// Verify checks the opening against the commitment retained before play.
func Verify(expected Commitment, opening Material) error {
	if expected.Context.Version != Version || len(opening.Salt) != 32 || len(opening.Seed) == 0 {
		return errors.New("invalid commitment opening")
	}
	want, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	got, err := json.Marshal(opening.Commitment)
	if err != nil {
		return err
	}
	want, err = api.CanonicalJSON(want)
	if err != nil {
		return err
	}
	got, err = api.CanonicalJSON(got)
	if err != nil {
		return err
	}
	if string(want) != string(got) {
		return errors.New("commitment context changed")
	}
	hash, err := opening.hash()
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(expected.Hash)) != 1 {
		return errors.New("commitment mismatch")
	}
	return nil
}
