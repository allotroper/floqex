package site

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const DefaultAdminUsername = "admin"

// Concurrent first starts must contend on an identity that survives renaming.
const initialAdminID = 1

type AdminAccount struct {
	ID                 uint64 `gorm:"primaryKey"`
	Username           string `gorm:"size:64;not null;uniqueIndex"`
	PasswordHash       string `json:"-" gorm:"not null"`
	MustChangePassword bool
	SessionVersion     int64 `gorm:"not null;default:0"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type AdminSession struct {
	Digest         string `gorm:"size:64;primaryKey"`
	AdminID        uint64 `gorm:"index;not null"`
	SessionVersion int64
	ExpiresAt      time.Time `gorm:"index"`
}

var (
	ErrStaleSession = errors.New("登录已失效，请重新登录")
	ErrAdminChanged = errors.New("后台账号已更新，请刷新后重试")
)

func SessionDigest(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

// EnsureAdmin only returns a password to the process which committed the insert.
func EnsureAdmin(db *gorm.DB) (string, error) {
	if _, err := Load(db); err != nil {
		return "", err
	}
	var count int64
	if err := db.Model(&AdminAccount{}).Count(&count).Error; err != nil || count != 0 {
		return "", err
	}
	password := rand.Text()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&AdminAccount{
		ID: initialAdminID, Username: DefaultAdminUsername, PasswordHash: string(hash), MustChangePassword: true,
	})
	if result.Error != nil || result.RowsAffected == 0 {
		return "", result.Error
	}
	return password, nil
}

// IssueSession checks the login identity again after the bcrypt operation.
func IssueSession(tx *gorm.DB, account AdminAccount) (string, error) {
	var current AdminAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, account.ID).Error; err != nil {
		return "", err
	}
	if current.SessionVersion != account.SessionVersion || current.Username != account.Username {
		return "", ErrStaleSession
	}
	now := time.Now()
	if err := tx.Where("expires_at <= ?", now).Delete(&AdminSession{}).Error; err != nil {
		return "", err
	}
	token := rand.Text()
	err := tx.Create(&AdminSession{Digest: SessionDigest(token), AdminID: account.ID,
		SessionVersion: account.SessionVersion, ExpiresAt: now.Add(12 * time.Hour)}).Error
	return token, err
}

func Authenticate(db *gorm.DB, digest string) (AdminAccount, error) {
	var a AdminAccount
	err := db.Joins("JOIN admin_sessions s ON s.admin_id = admin_accounts.id AND s.session_version = admin_accounts.session_version").
		Where("s.digest = ? AND s.expires_at > ?", digest, time.Now()).First(&a).Error
	return a, err
}

func ChangeUsername(db *gorm.DB, a AdminAccount, username string) error {
	if a.Username == username {
		return nil
	}
	result := db.Model(&AdminAccount{}).
		Where("id = ? AND session_version = ? AND username = ?", a.ID, a.SessionVersion, a.Username).
		Update("username", username)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAdminChanged
	}
	return nil
}

// ChangePassword revokes all previously issued sessions atomically. A normal
// password change returns a fresh session, while CLI resets require a new login.
func ChangePassword(db *gorm.DB, a AdminAccount, password string, reset bool) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	var token string
	err = db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&AdminAccount{}).
			Where("id = ? AND session_version = ? AND username = ?", a.ID, a.SessionVersion, a.Username).
			Updates(map[string]any{"password_hash": string(hash), "session_version": a.SessionVersion + 1, "must_change_password": reset})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrStaleSession
		}
		if err := tx.Where("admin_id = ?", a.ID).Delete(&AdminSession{}).Error; err != nil {
			return err
		}
		if reset {
			return nil
		}
		a.SessionVersion++
		var issueErr error
		token, issueErr = IssueSession(tx, a)
		return issueErr
	})
	return token, err
}

func ResetPassword(db *gorm.DB) (username, password string, err error) {
	var a AdminAccount
	if err := db.First(&a).Error; err != nil {
		return "", "", err
	}
	password = rand.Text()
	if _, err := ChangePassword(db, a, password, true); err != nil {
		return "", "", err
	}
	return a.Username, password, nil
}
