package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// tests/vectors/autorun-bounds.json is made by the Python tool and run by its tests too: the same concept gives the same block (or
// the same errors), and the same value the same verdict, in both languages.
type boundsVectors struct {
	Blocks []struct {
		Name  string `json:"name"`
		Text  string `json:"text"`
		Block *struct {
			By     []string         `json:"by"`
			Values map[string][]any `json:"values"`
			Limit  []any            `json:"limit"`
			Go     string           `json:"go"`
			Term   []any            `json:"term"`
		} `json:"block"`
		Errors []string `json:"errors"`
	} `json:"blocks"`
	Values []struct {
		Name   string `json:"name"`
		Value  string `json:"value"`
		Bound  []any  `json:"bound"`
		Reason string `json:"reason"`
		Secret bool   `json:"secret"`
	} `json:"values"`
}

func loadBounds(t *testing.T) boundsVectors {
	t.Helper()
	raw, err := os.ReadFile("../../tests/vectors/autorun-bounds.json")
	if err != nil {
		t.Fatal(err)
	}
	var v boundsVectors
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Blocks) < 15 || len(v.Values) < 20 {
		t.Fatalf("vectors: %v", err)
	}
	return v
}

func TestAutorunBlockVectors(t *testing.T) {
	for _, c := range loadBounds(t).Blocks {
		b, errs := ParseAutorun(c.Text)
		if c.Block == nil {
			if b != nil || !reflect.DeepEqual(append([]string{}, errs...), append([]string{}, c.Errors...)) {
				t.Errorf("%s: want errors %q, got %v %q", c.Name, c.Errors, b != nil, errs)
			}
			continue
		}
		if b == nil || len(errs) != 0 {
			t.Errorf("%s: no block: %q", c.Name, errs)
			continue
		}
		if !reflect.DeepEqual(b.By, c.Block.By) || len(b.Values) != len(c.Block.Values) {
			t.Errorf("%s: by %v values %d, want %v %d", c.Name, b.By, len(b.Values), c.Block.By, len(c.Block.Values))
		}
		for name, want := range c.Block.Values {
			got := b.Values[name]
			if got == nil || got.Kind != want[0] {
				t.Errorf("%s: %s: %v want %v", c.Name, name, got, want)
				continue
			}
			switch got.Kind {
			case "in":
				items := []string{}
				for _, x := range want[1].([]any) {
					items = append(items, x.(string))
				}
				if !reflect.DeepEqual(got.Items, items) {
					t.Errorf("%s: %s items %q want %q", c.Name, name, got.Items, items)
				}
			case "matches":
				if got.Arg != want[1].(string) {
					t.Errorf("%s: %s regex %q want %q", c.Name, name, got.Arg, want[1])
				}
			}
		}
		if float64(b.Limit) != c.Block.Limit[0] || float64(b.LimitSecs) != c.Block.Limit[1] || b.LimitLabel != c.Block.Limit[2] {
			t.Errorf("%s: limit %d %d %q want %v", c.Name, b.Limit, b.LimitSecs, b.LimitLabel, c.Block.Limit)
		}
		if b.Go != c.Block.Go {
			t.Errorf("%s: go %q want %q", c.Name, b.Go, c.Block.Go)
		}
		if float64(b.TermSecs) != c.Block.Term[0] || b.TermLabel != c.Block.Term[1] {
			t.Errorf("%s: term %d %q want %v", c.Name, b.TermSecs, b.TermLabel, c.Block.Term)
		}
	}
}

func TestStandingTermOptionsVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/standing-terms.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		Name    string       `json:"name"`
		Secs    int64        `json:"secs"`
		Label   string       `json:"label"`
		Options []TermOption `json:"options"`
	}
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 7 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, c := range vs {
		if got := StandingTermOptions(c.Secs, c.Label); !reflect.DeepEqual(got, c.Options) {
			t.Errorf("%s: got %+v, want %+v", c.Name, got, c.Options)
		}
	}
	if got := TermText(43200); got != "12h" {
		t.Fatalf("term text: %q", got)
	}
}

func TestAutorunValueVectors(t *testing.T) {
	for _, c := range loadBounds(t).Values {
		b := &Bound{Kind: c.Bound[0].(string)}
		switch b.Kind {
		case "in":
			for _, x := range c.Bound[1].([]any) {
				b.Items = append(b.Items, x.(string))
			}
		case "matches":
			parsed, errs := ParseAutorun("autorun:\n  by: r\n  values: X matches /" + c.Bound[1].(string) + "/\n  limit: 1 per 1d\n")
			if parsed == nil {
				t.Fatalf("%s: %q", c.Name, errs)
			}
			b = parsed.Values["X"]
		}
		if got := CheckValue(c.Name, c.Value, b); got != c.Reason {
			t.Errorf("%s=%q: got %q, want %q", c.Name, c.Value, got, c.Reason)
		}
		if IsSecret(c.Name) != c.Secret {
			t.Errorf("%s: secret %v", c.Name, IsSecret(c.Name))
		}
	}
}

func TestAutorunARegexRE2CannotTakeMakesTheBlockUnreadable(t *testing.T) {
	_, errs := ParseAutorun("autorun:\n  by: r\n  values: X matches /(?=a)a/\n  limit: 1 per 1d\n")
	if len(errs) != 1 || !strings.HasPrefix(errs[0], "autorun values: the regex of X does not compile: ") {
		t.Fatalf("got %q", errs)
	}
}
