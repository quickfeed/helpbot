package database

import (
	"errors"

	"github.com/Raytar/helpbot/models"
)

// ErrNotWaiting is returned when an assistant has no waiting status to clear.
var ErrNotWaiting = errors.New("assistant is not waiting")

// CancelWaitingAssistant clears the assistant's waiting status in one guild.
func (db *Database) CancelWaitingAssistant(guildID, assistantID string) error {
	result := db.conn.Model(&models.Assistant{}).
		Where("user_id = ? AND guild_id = ? AND waiting = ?", assistantID, guildID, true).
		Update("waiting", false)
	if result.Error != nil {
		db.log.Error("Failed to clear assistant waiting status", "error", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotWaiting
	}
	return nil
}

func (db *Database) GetOrCreateAssistant(assistant *models.Assistant) (a *models.Assistant, err error) {
	if err := db.conn.Model(assistant).Where("user_id = ? AND guild_id = ?", assistant.UserID, assistant.GuildID).FirstOrCreate(&assistant).Error; err != nil {
		db.log.Error("Failed to get assistant from DB", "error", err)
		return nil, err
	}
	return assistant, nil
}
