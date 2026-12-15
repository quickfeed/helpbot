package database

import (
	"errors"
	"testing"

	"github.com/Raytar/helpbot/models"
)

func TestCancelWaitingAssistantIsScopedToGuild(t *testing.T) {
	db := setupTestDatabase(t, nil)
	// An empty queue marks the assistant as waiting in each guild.
	for _, guild := range []string{"first", "second"} {
		if _, err := db.AssignNextRequest("assistant", guild); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.CancelWaitingAssistant("second", "assistant"); err != nil {
		t.Fatalf("CancelWaitingAssistant: %v", err)
	}

	for guild, want := range map[string]bool{"first": true, "second": false} {
		var got models.Assistant
		if err := db.conn.Where("user_id = ? AND guild_id = ?", "assistant", guild).First(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.Waiting != want {
			t.Errorf("guild %s: waiting = %v, want %v", guild, got.Waiting, want)
		}
	}
	if err := db.CancelWaitingAssistant("second", "assistant"); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("second cancel = %v, want ErrNotWaiting", err)
	}
}

func TestCancelWaitingAssistantUnknownAssistant(t *testing.T) {
	db := setupTestDatabase(t, nil)
	if err := db.CancelWaitingAssistant("guild", "missing"); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("CancelWaitingAssistant() = %v, want ErrNotWaiting", err)
	}
}
