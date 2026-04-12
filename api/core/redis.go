package core

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/redis"
)

func SetupRedis() {
	redis.ConnectRedis(
		fmt.Sprintf("%v:%v", config.GetString("redis.host"), config.GetString("redis.port")),
		config.GetString("redis.username"),
		config.GetString("redis.password"),
		config.GetInt("redis.database"),
	)
}
