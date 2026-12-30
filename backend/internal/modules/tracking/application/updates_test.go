package application

import (
	"strings"
	"testing"
)

func TestInvalidMapCursorsFailClosed(t *testing.T) {
	id := "176b0000-0000-4000-a000-000000000002"
	bad := "00000000-0000-0000-0000-000000000000"
	valid := []WatchTrip{{TripID: id, Revision: 1}}
	for _, req := range []LiveListRequest{
		{Watch: []WatchTrip{}}, {Watch: append(valid, valid...)}, {Watch: []WatchTrip{{TripID: bad, Revision: 1}}},
		{Watch: []WatchTrip{{TripID: id, Revision: 0}}}, {Watch: valid, PageAfter: &id}, {PageAfter: &bad},
		{AlertRequest: AlertRequest{Known: []string{id, id}}}, {AlertRequest: AlertRequest{Revision: strings.Repeat("G", 64)}},
	} {
		req.Limit = 100
		if req.Validate() == nil {
			t.Fatal("accepted malformed cursor")
		}
	}
	if (LiveListRequest{Watch: valid, Limit: 100}).Validate() != nil {
		t.Fatal("rejected valid watch")
	}
	if (ReplayRequest{TripID: id, SinceRevision: -1}).Validate() == nil {
		t.Fatal("negative replay revision")
	}
}
