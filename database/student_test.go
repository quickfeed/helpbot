package database

import (
	"testing"

	"github.com/Raytar/helpbot/models"
)

func TestDeleteStudentIsScopedAndPermanent(t *testing.T) {
	db := setupTestDatabase(t, nil)
	for _, guild := range []string{"guild", "other"} {
		if err := db.CreateStudent(&models.Student{UserID: "student", GuildID: guild, GithubLogin: "login"}); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.DeleteStudent("guild", "student"); err != nil {
		t.Fatalf("DeleteStudent: %v", err)
	}
	if err := db.DeleteStudent("guild", "student"); err != nil {
		t.Fatalf("repeated DeleteStudent: %v", err)
	}

	for guild, want := range map[string]int64{"guild": 0, "other": 1} {
		var count int64
		if err := db.conn.Unscoped().Model(&models.Student{}).
			Where("user_id = ? AND guild_id = ?", "student", guild).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Errorf("guild %s: %d student rows, want %d", guild, count, want)
		}
	}
}
