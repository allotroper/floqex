// Package site holds the installation state shared by the admin and public APIs.
package site

import (
	"time"

	"gorm.io/gorm"
)

type Settings struct {
	ID                        int    `gorm:"primaryKey;autoIncrement:false"`
	InstallOrigin             string `gorm:"not null"`
	InitializedAt             *time.Time
	Revision                  int64 `gorm:"not null"`
	RegistrationEnabled       bool
	EmailVerificationRequired bool
	ServerURL                 string `gorm:"column:server_url;size:512;not null;default:''"`
	APIPrefix                 string `gorm:"column:api_prefix;size:2048;not null;default:'/api'"`
	MailSource                string `gorm:"not null"`
	SMTPHost                  string
	SMTPPort                  int
	SMTPUsername              string
	SMTPPasswordCiphertext    string `json:"-"`
	FromAddress               string
	FromName                  string
	UpdatedAt                 time.Time
}

func (Settings) TableName() string { return "system_settings" }

func Load(db *gorm.DB) (Settings, error) {
	var settings Settings
	err := db.First(&settings, 1).Error
	return settings, err
}
