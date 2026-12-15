package database

import (
	"github.com/Raytar/helpbot/models"
	"gorm.io/gorm"
)

// DeleteStudent permanently removes the student's registration in the guild.
// Deleting a student who is not registered is not an error.
func (db *Database) DeleteStudent(guildID, userID string) error {
	return db.conn.Unscoped().
		Where("user_id = ? AND guild_id = ?", userID, guildID).
		Delete(&models.Student{}).Error
}

func (db *Database) CreateStudent(student *models.Student) error {
	if err := db.conn.Create(student).Error; err != nil {
		db.log.Error("Failed to create student", "error", err)
		return err
	}
	return nil
}

func (db *Database) GetStudent(s *models.Student) (student *models.Student, err error) {
	if err := db.conn.Model(student).Where("user_id = ? AND github_login = ?", s.UserID, s.GithubLogin).First(&student).Error; err != nil {
		db.log.Error("Failed to get student from DB", "error", err)
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return
}
