package core_app_memory_config

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
)

func GetMulti(wheres map[string]interface{}) (row CoreAppMemoryConfig) {
	database.DB.Where(wheres).First(&row)
	return
}

func GetByAppId(appId string) (row CoreAppMemoryConfig) {
	if appId == "" {
		return
	}
	database.DB.Where(fmt.Sprintf("%s = ?", "app_id"), appId).First(&row)
	return
}
