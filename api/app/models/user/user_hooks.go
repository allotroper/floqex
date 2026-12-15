package user

import (
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// BaseModel.BeforeSave would generate another ID for Model(&User{}) updates.
// IDs belong to inserts only, including when a session version is updated.
func (*User) BeforeSave(*gorm.DB) error { return nil }

// Create always accepts plaintext, including 60-byte values that resemble bcrypt hashes.
func (userModel *User) BeforeCreate(tx *gorm.DB) error {
	if err := userModel.BaseModel.BeforeCreate(tx); err != nil {
		return err
	}
	hash, err := hashPassword(userModel.Password)
	if err == nil {
		userModel.Password = hash
	}
	return err
}

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 14)
	return string(bytes), err
}
