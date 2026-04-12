package user

import (
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/library/hash"
)

func (userModel *User) BeforeSave(tx *gorm.DB) (err error) {

	if !hash.BcryptIsHashed(userModel.Password) {
		userModel.Password = hash.BcryptHash(userModel.Password)
	}

	return
}
