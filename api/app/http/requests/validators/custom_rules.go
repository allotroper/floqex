package validators

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"

	"github.com/thedevsaddam/govalidator"
)

func init() {
	govalidator.AddCustomRule("snowflake", func(field string, rule string, message string, value interface{}) error {
		s, ok := value.(string)
		if !ok {
			if message != "" {
				return errors.New(message)
			}
			return fmt.Errorf("%s 格式无效", field)
		}
		if snowflake.IsSnowflakeID(s) {
			return nil
		}
		if message != "" {
			return errors.New(message)
		}
		return fmt.Errorf("%s 格式无效", field)
	})

	govalidator.AddCustomRule("not_exists", func(field string, rule string, message string, value interface{}) error {
		rng := strings.Split(strings.TrimPrefix(rule, "not_exists:"), ",")

		tableName := rng[0]
		dbFiled := rng[1]

		var exceptID string
		if len(rng) > 2 {
			exceptID = rng[2]
		}

		exceptField := "id"
		if len(rng) > 3 {
			exceptField = rng[3]
		}

		requestValue := value.(string)

		query := database.DB.Table(tableName).Where(dbFiled+" = ?", requestValue)

		if len(exceptID) > 0 {
			query.Where(fmt.Sprintf("%s != ?", exceptField), exceptID)
		}

		var count int64
		query.Count(&count)

		if count != 0 {
			if message != "" {
				return errors.New(message)
			}
			return fmt.Errorf("%v 已被占用", requestValue)
		}
		return nil
	})

	govalidator.AddCustomRule("max_cn", func(field string, rule string, message string, value interface{}) error {
		valLength := utf8.RuneCountInString(value.(string))
		l, _ := strconv.Atoi(strings.TrimPrefix(rule, "max_cn:"))
		if valLength > l {
			if message != "" {
				return errors.New(message)
			}
			return fmt.Errorf("长度不能超过 %d 个字", l)
		}
		return nil
	})

	govalidator.AddCustomRule("min_cn", func(field string, rule string, message string, value interface{}) error {
		valLength := utf8.RuneCountInString(value.(string))
		l, _ := strconv.Atoi(strings.TrimPrefix(rule, "min_cn:"))
		if valLength < l {
			if message != "" {
				return errors.New(message)
			}
			return fmt.Errorf("长度需大于 %d 个字", l)
		}
		return nil
	})

	govalidator.AddCustomRule("exists", func(field string, rule string, message string, value interface{}) error {
		rng := strings.Split(strings.TrimPrefix(rule, "exists:"), ",")

		tableName := rng[0]
		dbFiled := rng[1]

		requestValue := value.(string)

		var count int64
		database.DB.Table(tableName).Where(dbFiled+" = ?", requestValue).Count(&count)
		if count == 0 {
			if message != "" {
				return errors.New(message)
			}
			return fmt.Errorf("%v 不存在", requestValue)
		}
		return nil
	})
}
