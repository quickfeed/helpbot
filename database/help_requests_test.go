package database

import (
	"testing"
	"time"

	"github.com/Raytar/helpbot/models"
	"gorm.io/gorm"
)

func TestQueuePositionOrdering(t *testing.T) {
	db := setupTestDatabase(t, nil)

	now := time.Now().UTC()
	requests := []models.HelpRequest{
		{Model: gorm.Model{CreatedAt: now}, StudentUserID: "second", GuildID: "course"},
		{Model: gorm.Model{CreatedAt: now.Add(-time.Minute)}, StudentUserID: "first", GuildID: "course"},
		{Model: gorm.Model{CreatedAt: now}, StudentUserID: "third", GuildID: "course"},
		{Model: gorm.Model{CreatedAt: now.Add(-time.Hour)}, StudentUserID: "done", GuildID: "course", Done: true},
		{Model: gorm.Model{CreatedAt: now.Add(-time.Hour)}, StudentUserID: "deleted", GuildID: "course"},
		{Model: gorm.Model{CreatedAt: now.Add(-time.Hour)}, StudentUserID: "third", GuildID: "other"},
	}
	for i := range requests {
		if err := db.CreateHelpRequest(&requests[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.conn.Delete(&requests[4]).Error; err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		guild, user string
		want        int
	}{
		{"course", "first", 1},
		{"course", "second", 2},
		{"course", "third", 3},
		{"course", "done", 0},
		{"course", "deleted", 0},
		{"course", "missing", 0},
		{"other", "third", 1},
		{"empty", "first", 0},
	} {
		got, err := db.GetQueuePosition(tt.guild, tt.user)
		if err != nil || got != tt.want {
			t.Errorf("GetQueuePosition(%q, %q) = %d, %v; want %d, nil", tt.guild, tt.user, got, err, tt.want)
		}
	}
	waiting, err := db.GetWaitingRequests("course", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(waiting) != 3 {
		t.Fatalf("got %d waiting requests", len(waiting))
	}
	for i, user := range []string{"first", "second", "third"} {
		if waiting[i].StudentUserID != user {
			t.Errorf("waiting[%d] = %q, want %q", i, waiting[i].StudentUserID, user)
		}
		req, err := db.AssignNextRequest("assistant", "course")
		if err != nil {
			t.Fatal(err)
		}
		if req.StudentUserID != user {
			t.Errorf("assigned %q, want %q", req.StudentUserID, user)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if pos, err := db.GetQueuePosition("course", "first"); err == nil || pos != -1 {
		t.Fatalf("closed database returned %d, %v; want -1 and error", pos, err)
	}
}

func TestCreateAndRetrieveHelpRequests(t *testing.T) {
	db := setupTestDatabase(t, nil)

	db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "1", GuildID: "1", Student: models.Student{}, Done: true})
	req := &models.HelpRequest{StudentUserID: "1", GuildID: "1"}
	got, err := db.GetHelpRequest(req)
	if err != nil {
		t.Fatalf("GetHelpRequest failed: %v", err)
	}
	if got.StudentUserID != "1" || got.GuildID != "1" || got.Done != true {
		t.Errorf("GetHelpRequest returned wrong data: got %+v, want %+v", got, req)
	}
}

func TestGetPosInQueue(t *testing.T) {
	db := setupTestDatabase(t, nil)
	db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "1", GuildID: "1", Student: models.Student{}})
	db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "2", GuildID: "1", Student: models.Student{}})
	db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "3", GuildID: "1", Student: models.Student{}, Done: true})
	db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "4", GuildID: "1", Student: models.Student{}})

	check := func(studentID, guildID string, want int) {
		if pos, err := db.GetQueuePosition(guildID, studentID); err != nil {
			t.Errorf("getPosInQueue(%s, %s): %v", studentID, guildID, err)
		} else if pos != want {
			t.Errorf("getPosInQueue(%s, %s): got %d, want %d", studentID, guildID, pos, want)
		}
	}

	// Check positions in the queue
	check("1", "1", 1)
	check("2", "1", 2)
	check("3", "1", 0)
	check("4", "1", 3)
}
