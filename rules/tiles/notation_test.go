package tiles

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestStandard136(t *testing.T) {
	set := Standard136()
	if err := set.Validate(); err != nil || set.Count() != 136 {
		t.Fatal(set, err)
	}
	ids := make([]ID, Capacity)
	for i := range ids {
		ids[i] = ID(i)
		if !set.Contains(ids[i]) || set.Red(ids[i]) {
			t.Fatal("default set includes red or missing tile", i)
		}
	}
	text, err := Format(ids)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(text)
	if err != nil || !slices.Equal(ids, parsed) {
		t.Fatal("full deck does not round trip", text, err)
	}
	fives, err := Parse("5555m")
	if err != nil || !slices.Equal(fives, []ID{16, 17, 18, 19}) {
		t.Fatal(fives, err)
	}
	encoded, err := json.Marshal(fives)
	if err != nil || string(encoded) != "[16,17,18,19]" {
		t.Fatal(string(encoded), err)
	}
	set.Copies[0] = 0
	if Standard136().Count() != 136 {
		t.Fatal("constructor shares mutable defaults")
	}
}
func TestNotationGrammar(t *testing.T) {
	for _, tc := range []struct{ input, canonical string }{
		{"", ""}, {" \t\r\n", ""}, {"123m456p789s1234567z", "123m456p789s1234567z"},
		{"7z31m2p1m", "113m2p7z"}, {"123m 456p\n789s\t11z", "123m456p789s11z"},
	} {
		ids, err := Parse(tc.input)
		if err != nil {
			t.Fatal(tc.input, err)
		}
		text, err := Format(ids)
		if err != nil || text != tc.canonical {
			t.Fatal(tc.input, text, err)
		}
	}
	for _, text := range []string{"0m", "0555m", "11111m", "55555m", "8z", "9z", "0z", "1x", "m", "123", "1 m", "12\n3m", "１m", "1M", "123m!", strings.Repeat("1", 137) + "m"} {
		if _, err := Parse(text); err == nil {
			t.Fatal("invalid notation accepted", text)
		}
	}
}
func TestExplicitRedProfile(t *testing.T) {
	set := Standard136()
	set.RedFives = [3]uint8{1, 1, 1}
	ids, err := ParseWithSet("5m0m0555p0555s", set)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids[:2], []ID{17, 16}) || !set.Red(16) || set.Red(17) {
		t.Fatal(ids)
	}
	before := slices.Clone(ids)
	text, err := FormatWithSet(ids, set)
	if err != nil || text != "05m0555p0555s" || !slices.Equal(before, ids) {
		t.Fatal(text, err)
	}
	for _, text := range []string{"00m", "5555m", "0000s"} {
		if _, err := ParseWithSet(text, set); err == nil {
			t.Fatal("red copy constraint bypassed", text)
		}
	}
	// Red markings come from the explicit profile, not from physical ID alone.
	plain, err := Format([]ID{16})
	if err != nil || plain != "5m" {
		t.Fatal(plain, err)
	}
	if _, err = Parse(text); err == nil {
		t.Fatal("default silently enabled red tiles")
	}
}
func TestSubsetSetsKeepIDs(t *testing.T) {
	set := Standard136()
	for i := 27; i < TypeCount; i++ {
		set.Copies[i] = 0
	}
	if set.Count() != 108 {
		t.Fatal(set.Count())
	}
	if _, err := ParseWithSet("1z", set); err == nil {
		t.Fatal("honor outside subset accepted")
	}
	ids, err := ParseWithSet("9s1m5p", set)
	if err != nil || !slices.Equal(ids, []ID{104, 0, 52}) {
		t.Fatal("subset renumbered tiles", ids, err)
	}
	for i := 1; i < 8; i++ {
		set.Copies[i] = 0
	}
	if _, err = ParseWithSet("2m", set); err == nil {
		t.Fatal("removed rank accepted")
	}
	if _, err = FormatWithSet([]ID{4}, set); err == nil {
		t.Fatal("removed ID formatted")
	}
}
func TestInvalidSetsAndIDs(t *testing.T) {
	empty := Set{}
	excess := Standard136()
	excess.Copies[0] = 5
	red := Standard136()
	red.Copies[4] = 1
	red.RedFives[0] = 2
	for _, set := range []Set{empty, excess, red} {
		if set.Validate() == nil {
			t.Fatal("invalid set")
		}
		if _, err := ParseWithSet("1m", set); err == nil {
			t.Fatal("invalid parse set")
		}
		if _, err := FormatWithSet(nil, set); err == nil {
			t.Fatal("invalid format set")
		}
	}
	for _, ids := range [][]ID{{0, 0}, {136}, {255}} {
		if _, err := Format(ids); err == nil {
			t.Fatal("invalid IDs", ids)
		}
	}
}
func FuzzNotationRoundTrip(f *testing.F) {
	f.Add("123m456p789s11z")
	f.Add("5555m")
	f.Fuzz(func(t *testing.T, text string) {
		ids, err := Parse(text)
		if err != nil {
			return
		}
		before := slices.Clone(ids)
		canonical, err := Format(ids)
		if err != nil || !slices.Equal(ids, before) {
			t.Fatal(err)
		}
		again, err := Parse(canonical)
		if err != nil {
			t.Fatal(err)
		}
		sorted := slices.Clone(ids)
		slices.Sort(sorted)
		if !reflect.DeepEqual(sorted, again) {
			t.Fatal("tile multiset changed", ids, again)
		}
	})
}
