package app

import (
	"testing"
	"time"

	"github.com/cometbft/cometbft/evidence"
	cmttypes "github.com/cometbft/cometbft/types"
)

// TestEvidenceWindowReview tests proposed consensus parameters. It does not
// change any app state or production network configuration.
func TestEvidenceWindowReview(t *testing.T) {
	origin := time.Unix(1_700_000_000, 0).UTC()
	old := cmttypes.EvidenceParams{MaxAgeNumBlocks: 100000, MaxAgeDuration: 48 * time.Hour, MaxBytes: 65536}
	proposed := cmttypes.EvidenceParams{MaxAgeNumBlocks: 806400, MaxAgeDuration: 28 * 24 * time.Hour, MaxBytes: 65536}
	if !evidence.IsEvidenceExpired(200001, origin.Add(7*24*time.Hour), 1, origin, old) {
		t.Fatal("reference parameters did not demonstrate early expiration")
	}
	for _, tc := range []struct {
		days        int
		height      int64
		wantExpired bool
	}{
		{21, 1000001, false}, {28, 1000001, false}, {29, 1000001, true},
		{29, 500001, false},
	} {
		got := evidence.IsEvidenceExpired(tc.height, origin.Add(time.Duration(tc.days)*24*time.Hour), 1, origin, proposed)
		if got != tc.wantExpired {
			t.Fatalf("%v: expiry=%v", tc, got)
		}
	}
}
