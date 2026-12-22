package models

import "gorm.io/gorm"

// TestCase is a struct that contains the input and output of the test case for task.
type TestCase struct {
	ID            int64 `gorm:"primaryKey"`
	TaskID        int64 `gorm:"not null"`
	InputFileID   int64 `gorm:"not null"`
	OutputFileID  int64 `gorm:"not null"`
	Order         int   `gorm:"not null"`
	TimeLimitMs   int64 `gorm:"not null"`
	MemoryLimitKB int64 `gorm:"not null"`
	Task          Task  `gorm:"foreignKey:TaskID; references:ID"`
	InputFile     File  `gorm:"foreignKey:InputFileID; references:ID"`
	OutputFile    File  `gorm:"foreignKey:OutputFileID; references:ID"`
	// Set when a newer archive replaces the test case; old submissions still reference it.
	DeletedAt gorm.DeletedAt `gorm:"index;default:null"`
}
