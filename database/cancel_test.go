package database

import (
	"errors"
	"testing"

	"github.com/Raytar/helpbot/models"
)

func TestCancelHelpRequestOnlyCancelsActiveRequest(t *testing.T) {
	db := setupTestDatabase(t, nil)
	finished := &models.HelpRequest{StudentUserID: "student", GuildID: "guild", Type: "help"}
	if err := db.CreateHelpRequest(finished); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AssignNextRequest("assistant", "guild"); err != nil {
		t.Fatal(err)
	}
	active := &models.HelpRequest{StudentUserID: "student", GuildID: "guild", Type: "approve"}
	other := &models.HelpRequest{StudentUserID: "student", GuildID: "other", Type: "help"}
	for _, req := range []*models.HelpRequest{active, other} {
		if err := db.CreateHelpRequest(req); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.CancelHelpRequest("guild", "student"); err != nil {
		t.Fatalf("CancelHelpRequest: %v", err)
	}

	for _, tt := range []struct {
		req        *models.HelpRequest
		wantDone   bool
		wantReason string
	}{
		{finished, true, "assistantNext"},
		{active, true, "userCancel"},
		{other, false, ""},
	} {
		var got models.HelpRequest
		if err := db.conn.First(&got, tt.req.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.Done != tt.wantDone || got.Reason != tt.wantReason {
			t.Errorf("request %d (%s/%s): done=%v reason=%q, want done=%v reason=%q",
				got.ID, got.GuildID, got.Type, got.Done, got.Reason, tt.wantDone, tt.wantReason)
		}
	}
}

func TestCancelHelpRequestWithoutActiveRequest(t *testing.T) {
	db := setupTestDatabase(t, nil)
	if err := db.CancelHelpRequest("guild", "student"); !errors.Is(err, ErrNoActiveRequest) {
		t.Fatalf("CancelHelpRequest() = %v, want ErrNoActiveRequest", err)
	}
}
