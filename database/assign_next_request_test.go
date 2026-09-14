package database

import (
	"testing"

	"github.com/Raytar/helpbot/models"
)

func TestAssignNextRequestEmptyQueuePersistsWaiting(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new assistant"
		if existing {
			name = "existing assistant"
		}
		t.Run(name, func(t *testing.T) {
			db := setupTestDatabase(t, nil)
			if existing {
				if err := db.conn.Create(&models.Assistant{UserID: "assistant", GuildID: "course"}).Error; err != nil {
					t.Fatal(err)
				}
			}

			request, err := db.AssignNextRequest("assistant", "course")
			if err != nil {
				t.Fatalf("empty queue returned an error: %v", err)
			}
			if request != nil {
				t.Fatalf("empty queue returned a request: %+v (error: %v)", request, err)
			}
			var stored models.Assistant
			if err := db.conn.Where("user_id = ? AND guild_id = ?", "assistant", "course").First(&stored).Error; err != nil {
				t.Fatalf("waiting assistant was not persisted: %v", err)
			}
			if !stored.Waiting {
				t.Error("assistant.Waiting = false after an empty queue; want true")
			}
		})
	}
}

func TestAssignNextRequestClearsWaiting(t *testing.T) {
	db := setupTestDatabase(t, nil)
	assistant := models.Assistant{UserID: "assistant", GuildID: "course", Waiting: true}
	if err := db.conn.Create(&assistant).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "student", GuildID: "course"}); err != nil {
		t.Fatal(err)
	}
	request, err := db.AssignNextRequest("assistant", "course")
	if err != nil {
		t.Fatal(err)
	}
	if request == nil {
		t.Fatal("assignment returned no request")
	}
	var stored models.Assistant
	if err := db.conn.First(&stored, assistant.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Waiting {
		t.Error("assistant.Waiting = true after assignment; want false")
	}
}

func TestAssignNextRequestReturnsPersistedState(t *testing.T) {
	db := setupTestDatabase(t, nil)
	if err := db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "student", GuildID: "course"}); err != nil {
		t.Fatal(err)
	}
	request, err := db.AssignNextRequest("assistant", "course")
	if err != nil {
		t.Fatal(err)
	}
	if request == nil {
		t.Fatal("assignment returned no request")
	}
	var stored models.HelpRequest
	if err := db.conn.First(&stored, request.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !stored.Done || stored.AssistantUserID != "assistant" || stored.DoneAt.IsZero() || stored.Reason != "assistantNext" {
		t.Fatalf("assignment was not persisted correctly: %+v", stored)
	}
	if request.Done != stored.Done {
		t.Errorf("returned Done = %v; stored = %v", request.Done, stored.Done)
	}
	if request.AssistantUserID != stored.AssistantUserID {
		t.Errorf("returned AssistantUserID = %q; stored = %q", request.AssistantUserID, stored.AssistantUserID)
	}
	if !request.DoneAt.Equal(stored.DoneAt) {
		t.Errorf("returned DoneAt = %v; stored = %v", request.DoneAt, stored.DoneAt)
	}
	if request.Reason != stored.Reason {
		t.Errorf("returned Reason = %q; stored = %q", request.Reason, stored.Reason)
	}
}

func TestAssignNextRequestRollsBackOnAssistantUpdateFailure(t *testing.T) {
	db := setupTestDatabase(t, nil)
	assistant := models.Assistant{UserID: "assistant", GuildID: "course", Waiting: true}
	if err := db.conn.Create(&assistant).Error; err != nil {
		t.Fatal(err)
	}
	request := models.HelpRequest{StudentUserID: "student", GuildID: "course"}
	if err := db.CreateHelpRequest(&request); err != nil {
		t.Fatal(err)
	}
	// Fail after the request update to verify that both writes are atomic.
	if err := db.conn.Exec(`CREATE TRIGGER fail_assistant_update BEFORE UPDATE ON assistants
		BEGIN SELECT RAISE(ABORT, 'assistant update failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	got, err := db.AssignNextRequest("assistant", "course")
	if err == nil || got != nil {
		t.Fatalf("got request %v, error %v; want nil request and error", got, err)
	}
	var stored models.HelpRequest
	if err := db.conn.First(&stored, request.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Done || stored.AssistantUserID != "" || !stored.DoneAt.IsZero() || stored.Reason != "" {
		t.Fatalf("failed assignment was not rolled back: %+v", stored)
	}
	var storedAssistant models.Assistant
	if err := db.conn.First(&storedAssistant, assistant.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !storedAssistant.Waiting || !storedAssistant.LastRequest.IsZero() {
		t.Fatalf("failed assignment changed assistant state: %+v", storedAssistant)
	}
}
