package snowflake

import (
	"github.com/bwmarrin/snowflake"
	"math"
	"regexp"
	"strconv"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/logger"
)

var Node *snowflake.Node

func InitSnowflakeNode() {
	var err error
	Node, err = snowflake.NewNode(config.GetInt64("app.snowflake.machine_id"))

	logger.LogIf(err)
}

func getID() snowflake.ID {
	return Node.Generate()
}

func GetStringID() string {
	return getID().String()
}

func GetInt64ID() int64 {
	return getID().Int64()
}

var snowflakeRe = regexp.MustCompile(`^[0-9]{15,19}$`)

func IsSnowflakeID(s string) bool {
	if !snowflakeRe.MatchString(s) {
		return false
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return false
	}
	
	return id > 0 && id < math.MaxInt64
}
