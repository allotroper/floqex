package user

import (
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"gorm.io/gorm"

	"github.com/gin-gonic/gin"
)

func IsEmailExist(email string) bool {
	var count int64
	database.DB.Model(User{}).Where("email = ?", email).Count(&count)
	return count > 0
}

func GetByMulti(loginID string) (userModel User) {
	database.DB.Where("email = ?", loginID).First(&userModel)
	return
}

func Get(id string) (userModel User) {
	database.DB.Where("id", id).Preload("Workspaces").First(&userModel)
	return
}

func GetByEmail(email string) (userModel User) {
	database.DB.Where("email = ?", email).First(&userModel)
	return
}

func GetLikeName(name string) (users []User) {
	database.DB.Where("name like ?", "%"+name+"%").Find(&users)
	return
}

func All() (users []User) {
	database.DB.Find(&users)
	return
}

func AllById(ids []string) (users []User) {
	database.DB.Where("id in ?", ids).Find(&users)
	return
}

// MapNamesByIDs 按用户 id 批量查询展示名（去重、忽略空 id；未查到的 id 不会出现在 map 中）。
func MapNamesByIDs(ids []string) map[string]string {
	if len(ids) == 0 {
		return map[string]string{}
	}
	seen := make(map[string]struct{}, len(ids))
	uniq := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return map[string]string{}
	}
	users := AllById(uniq)
	out := make(map[string]string, len(users))
	for _, u := range users {
		out[u.ID] = u.Name
	}
	return out
}

func MapEmailsByIDs(ids []string) map[string]string {
	if len(ids) == 0 {
		return map[string]string{}
	}
	seen := make(map[string]struct{}, len(ids))
	uniq := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return map[string]string{}
	}
	users := AllById(uniq)
	out := make(map[string]string, len(users))
	for _, u := range users {
		if u.Email != nil && *u.Email != "" {
			out[u.ID] = *u.Email
		}
	}
	return out
}

func Paginate(c *gin.Context, perPage int, wheres map[string]interface{}, orWheres map[string]interface{}) (users []User, paging paginator.Paging) {
	model := database.DB.Model(User{}).Preload("PreDoctor", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "name")
	}).Where(wheres)

	if _, exists := orWheres["id"]; exists {
		model = model.Or("id = ?", orWheres["id"].(string))
	}

	if _, exists := orWheres["name"]; exists {
		model = model.Or("name like ?", "%"+orWheres["name"].(string)+"%")
	}

	if _, exists := orWheres["ids"]; exists {
		model = model.Or("id in ?", orWheres["ids"].([]string))
	}

	paging = paginator.Paginate(
		c,
		model,
		&users,
		c.FullPath(),
		perPage,
		true,
	)
	return
}
