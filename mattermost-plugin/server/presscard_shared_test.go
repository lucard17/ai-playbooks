package main

import (
	"strings"
	"testing"
)

// consent-unify, group 2: the shared reader of a press (`readPress`) refuses an answer whose press record sits on another card, even
// when the press itself is a valid answer for this card. The table of presscard_test.go only sends a confirmation there, which the
// check of the record refuses by itself.
func TestReadPressRefusesAnAnswerRecordedOnAnotherCard(t *testing.T) {
	for _, k := range pressKinds {
		if !strings.HasPrefix(k.name, "standing-") && !strings.HasPrefix(k.name, "grant-") {
			continue
		}
		r := k.build(t)
		if !r.ask {
			continue
		}
		t.Run(k.name, func(t *testing.T) {
			other := r.e.card(cardOpts{})
			rec := r.e.press(other, r.base())
			before := r.snap()
			r.e.p.cardPress(r.card, rec.Id)
			if after := r.snap(); after != before {
				t.Errorf("an answer recorded on another card acted: %+v -> %+v", before, after)
			}
		})
	}
}
