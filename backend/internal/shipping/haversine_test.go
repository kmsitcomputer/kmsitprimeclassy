package shipping

import "testing"

func TestHaversineKmIsZeroForTheSamePoint(t *testing.T) {
	if got := haversineKm(-6.2, 106.8, -6.2, 106.8); got > 0.001 {
		t.Fatalf("same point distance = %v", got)
	}
}

func TestHaversineKmMatchesAShortCityHop(t *testing.T) {
	// Jakarta to a point about 11 km north. The result only needs to be in that range.
	got := haversineKm(-6.2, 106.816666, -6.1, 106.816666)
	if got < 10 || got > 12 {
		t.Fatalf("distance = %v km, want about 11", got)
	}
}
