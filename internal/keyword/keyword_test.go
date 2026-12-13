package keyword

import "testing"

func TestHit(t *testing.T) {
	cases := []struct {
		text   string
		inside bool
		fuzzy  bool
		ok     bool
		loose  bool
	}{
		{"INFO", false, false, true, false},
		{"info!", false, false, true, false},
		{"please INFO this", false, false, true, false},
		{"information", false, false, false, false},
		{"information", true, false, true, false},
		{"watch", false, false, false, false},
		{"watch", false, true, false, false},
		{"infp", false, true, true, true},
		{"please infp now", true, true, true, true},
		{"MAT\u200bCH", false, false, false, false},
		{"IN\u200bFO", false, false, true, false},
		{"", false, true, false, false},
	}
	for _, tc := range cases {
		ok, loose := Hit(tc.text, "INFO", tc.inside, tc.fuzzy)
		if ok != tc.ok || loose != tc.loose {
			t.Errorf("Hit(%q inside=%t fuzzy=%t) = %t,%t want %t,%t", tc.text, tc.inside, tc.fuzzy, ok, loose, tc.ok, tc.loose)
		}
	}
	ok, loose := Hit("macth", "MATCH", false, true)
	if !ok || !loose {
		t.Fatalf("transposition %t %t", ok, loose)
	}
}
