package main

import (
	"errors"
	"fmt"
	"testing"
)

type sqlStateErr struct{ code string }

func (e sqlStateErr) Error() string    { return "some driver error" }
func (e sqlStateErr) SQLState() string { return e.code }

func TestUniqueViolationIsRecognisedWithoutTheDriversType(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"a driver that names the state":      {sqlStateErr{"23505"}, true},
		"the same, wrapped":                  {fmt.Errorf("insert: %w", sqlStateErr{"23505"}), true},
		"another state":                      {sqlStateErr{"23503"}, false},
		"only the text of pq":                {errors.New(`pq: duplicate key value violates unique constraint "aipb_agreement_record"`), true},
		"only the text with the state":       {errors.New("ERROR: duplicate key value (SQLSTATE 23505)"), true},
		"an unrelated error":                 {errors.New("connection reset"), false},
		"nothing":                            {nil, false},
	} {
		if got := isUniqueViolation(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
