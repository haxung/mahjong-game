package engineapi

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestOpaqueStateBytesSurvivePersistence(t *testing.T) {
	raw := []byte("{\n  \"secret\":\"<牌>\", \"n\":9007199254740993\n}")
	blob := StateBlob{Version: "v1.0.0", Data: raw, Digest: Digest(raw)}
	encoded, err := json.Marshal(blob)
	if err != nil {
		t.Fatal(err)
	}
	var restored StateBlob
	if err = json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored.Data, raw) || !restored.Valid("v1.0.0") {
		t.Fatal("opaque state changed during storage")
	}
	restored.Data[0] = '['
	if restored.Valid("v1.0.0") {
		t.Fatal("corrupt state accepted")
	}
}
func TestCanonicalJSONPreservesLargeIntegers(t *testing.T) {
	b, err := CanonicalJSON(json.RawMessage(`{ "z":9007199254740993, "a":1 }`))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"a":1,"z":9007199254740993}` {
		t.Fatalf("lost precision: %s", b)
	}
	if _, err = CanonicalJSON(json.RawMessage(`{} {}`)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
