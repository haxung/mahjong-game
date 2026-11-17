package fairness

import (
	"bytes"
	"encoding/json"
	"testing"

	api "mahjong/pkg/engineapi"
)

func testMaterial(t *testing.T) Material {
	t.Helper()
	m, err := New(Context{SessionID: "session", HandID: "hand-1", RequestID: "start", Binding: api.Binding{Rules: api.RuleSpec{RulesetID: "riichi", RulesetVersion: "v1.0.0", Config: json.RawMessage(`{}`), ConfigHash: api.Digest([]byte(`{}`))}}, Seats: []api.SeatID{"0", "1"}, InitializationDigest: api.Digest([]byte(`{}`)), Policy: "participants"}, bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func TestVerifyAndTamper(t *testing.T) {
	original := testMaterial(t)
	if err := Verify(original.Commitment, original); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Material){func(m *Material) { m.Seed[0] ^= 1 }, func(m *Material) { m.Salt[0] ^= 1 }, func(m *Material) { m.Commitment.Context.HandID = "another" }, func(m *Material) { m.Commitment.Context.Binding.Rules.RulesetVersion = "v2.0.0" }, func(m *Material) { m.Commitment.Context.Policy = "public" }, func(m *Material) { m.Commitment.Hash = "forged" }} {
		encoded, _ := json.Marshal(original)
		var changed Material
		if err := json.Unmarshal(encoded, &changed); err != nil {
			t.Fatal(err)
		}
		change(&changed)
		if err := Verify(original.Commitment, changed); err == nil {
			t.Fatal("tampering accepted")
		}
	}
	again := testMaterial(t)
	if original.Commitment.Hash != again.Commitment.Hash {
		t.Fatal("commitment not deterministic")
	}
}
func TestCommitmentGolden(t *testing.T) {
	m := testMaterial(t)
	const expected = "a0ab5e2f8aa6c64b0da16373dc45097f5d49fe97807383a8ceafb9d9576f3087"
	if m.Commitment.Hash != expected {
		t.Fatalf("got %s", m.Commitment.Hash)
	}
}
