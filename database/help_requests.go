package database

import (
	"errors"
	"fmt"
	"time"

	"github.com/Raytar/helpbot/models"
	"gorm.io/gorm"
)

func (db *Database) ClearHelpRequests(assistantID, guildID string) error {
	return db.conn.Model(&models.HelpRequest{}).Where("done = ? AND guild_id = ?", false, guildID).Updates(map[string]any{
		"done":              true,
		"done_at":           time.Now(),
		"assistant_user_id": assistantID,
		"reason":            "assistantClear",
	}).Error
}

// GetWaitingRequests returns the oldest num requests that are not done. If num is 0, it returns all waiting requests.
//
//	db.GetWaitingRequests(0) // returns all waiting requests
//	db.GetWaitingRequests(5) // returns the 5 oldest waiting requests
func (db *Database) GetWaitingRequests(guildID string, num int) (requests []*models.HelpRequest, err error) {
	query := db.conn.Where("done = ? AND guild_id = ?", false, guildID).Order("created_at asc, id asc")
	if num > 0 {
		query = query.Limit(num)
	}
	err = query.Find(&requests).Error
	if err != nil {
		db.log.Error("Failed to get waiting requests from DB", "error", err)
	}
	return
}

// ErrNoActiveRequest is returned when a student has no waiting help request.
var ErrNoActiveRequest = errors.New("no active help request")

// CancelHelpRequest cancels the student's waiting request in the guild,
// leaving completed requests unchanged.
func (db *Database) CancelHelpRequest(guildID, studentID string) error {
	result := db.conn.Model(&models.HelpRequest{}).
		Where("student_user_id = ? AND guild_id = ? AND done = ?", studentID, guildID, false).
		Updates(map[string]any{
			"done":    true,
			"reason":  "userCancel",
			"done_at": time.Now(),
		})
	if result.Error != nil {
		db.log.Error("Failed to cancel help request", "error", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNoActiveRequest
	}
	db.log.Info("Canceled help request", "student_id", studentID, "guild_id", guildID)
	return nil
}

func (db *Database) CreateHelpRequest(request *models.HelpRequest) error {
	// Check if the user already has a help request
	var exists int64
	if err := db.conn.Model(&models.HelpRequest{}).Where("student_user_id = ? AND guild_id = ? AND done = ?", request.StudentUserID, request.GuildID, false).Count(&exists).Error; err != nil {
		db.log.Error("Failed to check if user has existing help request", "error", err)
		return err
	}

	if exists > 0 {
		return fmt.Errorf("you already have an active help request")
	}

	if err := db.conn.Create(request).Error; err != nil {
		db.log.Error("Failed to create help request", "error", err)
		return err
	}
	return nil
}

func (db *Database) GetHelpRequest(request *models.HelpRequest) (r *models.HelpRequest, err error) {
	if err := db.conn.Model(request).Where("student_user_id = ? AND guild_id = ?", request.StudentUserID, request.GuildID).First(&request).Error; err != nil {
		db.log.Error("Failed to get help request from DB", "error", err)
		return nil, err
	}
	return request, nil
}

// GetQueuePosition returns the user's 1-based position, or 0 if they are not waiting.
func (db *Database) GetQueuePosition(guildID, userID string) (int, error) {
	queue := db.conn.Model(&models.HelpRequest{}).
		Select("student_user_id, ROW_NUMBER() OVER (ORDER BY created_at ASC, id ASC) AS position").
		Where("done = ? AND guild_id = ?", false, guildID)

	var position int
	// Filter by user after ranking the whole guild's queue.
	err := db.conn.Table("(?) AS queue", queue).
		Select("COALESCE(MIN(position), 0)").
		Where("student_user_id = ?", userID).
		Scan(&position).Error
	if err != nil {
		return -1, fmt.Errorf("get queue position: %w", err)
	}
	return position, nil
}

// AssignNextRequest assigns the oldest waiting request. If the queue is empty,
// it marks the assistant as waiting and returns nil, nil.
func (db *Database) AssignNextRequest(assistantID, guildID string) (*models.HelpRequest, error) {
	var req *models.HelpRequest
	err := db.conn.Transaction(func(tx *gorm.DB) error {
		assistant := &models.Assistant{UserID: assistantID, GuildID: guildID}
		if err := tx.Where("user_id = ? AND guild_id = ?", assistantID, guildID).FirstOrCreate(assistant).Error; err != nil {
			db.log.Error("Failed to get assistant from DB", "error", err)
			return err
		}

		var request models.HelpRequest
		err := tx.Where("done = ? AND guild_id = ?", false, guildID).
			Order("created_at asc, id asc").Take(&request).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Returning nil commits the waiting state instead of rolling it back.
			if err := tx.Model(assistant).Update("waiting", true).Error; err != nil {
				db.log.Error("Failed to mark assistant as waiting", "error", err)
				return err
			}
			return nil
		}
		if err != nil {
			db.log.Error("Failed to get waiting request from DB", "error", err)
			return err
		}

		now := time.Now()
		// Updating the loaded models also keeps the returned state in sync.
		if err := tx.Model(&request).Updates(map[string]any{
			"assistant_user_id": assistantID,
			"done":              true,
			"done_at":           now,
			"reason":            "assistantNext",
		}).Error; err != nil {
			db.log.Error("Failed to update help request", "error", err)
			return fmt.Errorf("failed to assign next request: %w", err)
		}

		if err := tx.Model(assistant).Updates(map[string]any{
			"last_request": now,
			"waiting":      false,
		}).Error; err != nil {
			db.log.Error("Failed to update assistant", "error", err)
			return err
		}
		request.Assistant = *assistant
		req = &request
		return nil
	})
	if err != nil {
		return nil, err
	}
	return req, nil
}
