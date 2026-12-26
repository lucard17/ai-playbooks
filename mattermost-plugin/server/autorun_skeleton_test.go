package main

import (
	"encoding/json"
	"os"
	"testing"
)

// tests/vectors/autorun-skeleton.json is made by the Python tool and run by its tests too (tests/test_vectors.py): a concept with its
// placeholders in place and a run text made from it keep the same structure, or do not, in both languages.
func TestAutorunSkeletonVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/autorun-skeleton.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		Name    string `json:"name"`
		Concept string `json:"concept"`
		Run     string `json:"run"`
		OK      bool   `json:"ok"`
		Same    bool   `json:"same"`
	}
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 20 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
		base, errs := ParsePlan(v.Concept)
		if base == nil || len(errs) != 0 {
			t.Errorf("%s: the concept does not parse: %q", v.Name, errs)
			continue
		}
		run, errs := ParsePlan(v.Run)
		if run == nil || len(errs) != 0 {
			t.Errorf("%s: the run does not parse: %q", v.Name, errs)
			continue
		}
		if got := skeletonProblems(base, run) == ""; got != v.OK {
			t.Errorf("%s: skeleton ok %v, want %v", v.Name, got, v.OK)
		}
		if got := skeleton(base) == skeleton(run); got != v.Same {
			t.Errorf("%s: skeleton same %v, want %v", v.Name, got, v.Same)
		}
	}
}
