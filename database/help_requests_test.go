package database

import (
	"testing"
	"time"

	"github.com/Raytar/helpbot/models"
	"gorm.io/gorm"
)

func TestQueuePositionOrdering(t *testing.T) {
	db, err := OpenDatabase(":memory:", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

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
