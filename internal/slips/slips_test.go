package slips

import (
	"slices"
	"testing"
)

func TestIsSlipDistinguishesTyposFromValidWords(t *testing.T) {
	realSlips := []string{"propably", "becuase", "recieve", "seperate", "definately", "poeple"}
	for _, w := range realSlips {
		if !IsSlip(w) {
			t.Errorf("expected %q to be detected as a slip", w)
		}
	}
	notSlips := []string{
		"arguably", "nonviolent", "became", "paid", "said", "timespan",
		"colour", "manoeuvres", "practised", "hahaha", "sooo", "lol",
		"anthropocene", "disinformation", "deregulation", "cellphone", "smartphone", "don't", "cat",
	}
	for _, w := range notSlips {
		if IsSlip(w) {
			t.Errorf("expected %q NOT to be flagged as a slip", w)
		}
	}
}

func TestFindSkipsNamesAndAccents(t *testing.T) {
	got := Find("I propably met Zofia in Kraków with an iPhone becuase of communiqué.")
	want := []string{"propably", "becuase"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestKindsClassifiesSlips(t *testing.T) {
	kinds := Kinds([]string{"becuase", "seperate", "accomodate"})
	if !slices.Contains(kinds, "two letters swapped") ||
		!slices.Contains(kinds, "the wrong vowel") ||
		!slices.Contains(kinds, "one consonant where English doubles it") {
		t.Fatalf("unexpected kinds: %q", kinds)
	}
}
