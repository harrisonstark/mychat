package dedup

import "testing"

func TestClaimCompleteRelease(t *testing.T) {
	s := New(2)
	if !s.Claim("a") || s.Claim("a") {
		t.Fatal("claim")
	}
	s.Complete("a")
	if s.Claim("a") {
		t.Fatal("completed id was claimed again")
	}
	s.Release("a")
	if s.Claim("a") {
		t.Fatal("release must not forget a completed id")
	}

	fresh := New(2)
	if !fresh.Claim("b") {
		t.Fatal("claim b")
	}
	fresh.Release("b")
	if !fresh.Claim("b") {
		t.Fatal("released id should be claimable")
	}
}

func TestEvictsOldest(t *testing.T) {
	s := New(2)
	for _, id := range []string{"a", "b", "c"} {
		if !s.Claim(id) {
			t.Fatalf("claim %s", id)
		}
		s.Complete(id)
	}
	if !s.Claim("a") {
		t.Fatal("evicted id should be claimable")
	}
}
