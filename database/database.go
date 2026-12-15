package database

import (
	"log/slog"

	"github.com/Raytar/helpbot/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Database struct {
	conn *gorm.DB
	log  *slog.Logger
}

func OpenDatabase(path string, logger *slog.Logger) (*Database, error) {
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("component", "database")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger:                 NewGORMLogger(logger),
		SkipDefaultTransaction: false,
	})
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(
		&models.Student{},
		&models.Assistant{},
		&models.HelpRequest{},
		&models.Course{},
	); err != nil {
		if conn, connErr := db.DB(); connErr == nil {
			_ = conn.Close()
		}
		return nil, err
	}
	return &Database{db, logger}, nil
}

func (db *Database) Close() error {
	conn, err := db.conn.DB()
	if err != nil {
		return err
	}
	return conn.Close()
}
