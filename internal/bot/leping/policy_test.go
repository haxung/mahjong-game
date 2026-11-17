package leping

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	api "mahjong/pkg/engineapi"
)

func option(kind string, tiles ...int) api.ActionOption {
	b, _ := json.Marshal(parameters{Kind: kind, Tiles: tiles})
	return api.ActionOption{ID: kind, Type: "leping." + kind, Parameters: b}
}
func observation(hand []int, actions ...api.ActionOption) api.Observation {
	pub := table{Bonus: 28, Indicator: 108, Remaining: 20, Players: []player{{Seat: "0"}, {Seat: "1"}, {Seat: "2"}, {Seat: "3"}}}
	public, _ := json.Marshal(pub)
	private, _ := json.Marshal(private{Hand: hand})
	return api.Observation{Version: "leping/v1.0.0", Public: public, Private: private, Actions: actions}
}
func TestLegalWinAndRewardPriority(t *testing.T) {
	for _, kind := range []string{"tsumo", "ron", "reward"} {
		obs := observation([]int{0, 4, 8, 112}, option("discard", 0), option("pass"), option(kind))
		got, err := (Policy{}).Choose(context.Background(), "0", obs)
		if err != nil || !reflect.DeepEqual(got, obs.Actions[2]) {
			t.Fatal(kind, got, err)
		}
	}
}
func TestKeepsBonusAndGroupsDeterministically(t *testing.T) {
	hand := []int{0, 4, 8, 36, 40, 44, 72, 76, 80, 108, 109, 112, 113, 124}
	var options []api.ActionOption
	for _, tile := range hand {
		o := option("discard", tile)
		o.ID = string(rune('a' + tile))
		options = append(options, o)
	}
	obs := observation(hand, options...)
	before := string(obs.Private)
	first, err := (Policy{}).Choose(context.Background(), "0", obs)
	if err != nil {
		t.Fatal(err)
	}
	var p parameters
	if err := json.Unmarshal(first.Parameters, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Tiles) != 1 || p.Tiles[0] != 124 {
		t.Fatal("did not discard isolated nonbonus tile", p)
	}
	for i, j := 0, len(obs.Actions)-1; i < j; i, j = i+1, j-1 {
		obs.Actions[i], obs.Actions[j] = obs.Actions[j], obs.Actions[i]
	}
	next, err := (Policy{}).Choose(context.Background(), "0", obs)
	if err != nil || !reflect.DeepEqual(first, next) || string(obs.Private) != before {
		t.Fatal("unstable or mutating choice", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(obs.Public, &raw); err != nil {
		t.Fatal(err)
	}
	for _, p := range raw["players"].([]any) {
		p.(map[string]any)["hand"] = []int{999, -1, 7}
	}
	obs.Public, _ = json.Marshal(raw)
	same, err := (Policy{}).Choose(context.Background(), "0", obs)
	if err != nil || !reflect.DeepEqual(first, same) {
		t.Fatal("read opponent hidden hand", err)
	}
}
func TestPassAndContext(t *testing.T) {
	obs := observation([]int{0, 4, 8, 112}, option("pass"))
	got, err := (Policy{}).Choose(context.Background(), "0", obs)
	if err != nil || got.Type != "leping.pass" {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Policy{}).Choose(ctx, "0", obs); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := (Policy{}).Choose(context.Background(), "unknown", obs); err == nil {
		t.Fatal("missing seat accepted")
	}
	obs.Version = "riichi/v1.0.0"
	if _, err := (Policy{}).Choose(context.Background(), "0", obs); err == nil {
		t.Fatal("wrong variant accepted")
	}
}
func TestHonorChiAndKanOnlyReturnOfferedOptions(t *testing.T) {
	for _, kind := range []string{"chi", "pon", "minkan", "ankan", "kakan"} {
		hand := []int{0, 4, 8, 36, 40, 44, 72, 76, 80, 108, 109, 110, 111, 124}
		tiles := []int{108, 109}
		if kind == "minkan" {
			tiles = []int{108, 109, 110}
		}
		if kind == "ankan" {
			tiles = []int{108, 109, 110, 111}
		}
		if kind == "kakan" {
			tiles = []int{111}
		}
		obs := observation(hand, option(kind, tiles...), option("pass"), option("discard", 124))
		got, err := (Policy{}).Choose(context.Background(), "0", obs)
		if err != nil {
			t.Fatal(kind, err)
		}
		found := false
		for _, offered := range obs.Actions {
			found = found || reflect.DeepEqual(got, offered)
		}
		if !found {
			t.Fatal("invented action", got)
		}
	}
}
