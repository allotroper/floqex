package bus

import (
	"fmt"
	"reflect"
	"strings"
	"time"
	libq "github.com/allotroper/floqex/api/library/queue"
)

type queue struct {
	Connector *libq.Service
}

func getBusContainer(command Command) map[string]interface{} {
	res := make(map[string]interface{})

	res["container"] = command.Container
	res["correlation_id"] = command.CorrelationId
	res["command_name"] = command.Name
	return res
}

func serializeContainer(v interface{}) (jobMap string) {
	var resultStr string = "{"

	//1、反射传入的结构体
	reflectDataValue := reflect.ValueOf(v)
	reflectDataType := reflectDataValue.Type()
	if reflectDataValue.Kind() == reflect.Ptr {
		reflectDataValue = reflectDataValue.Elem()
	}
	if reflectDataType.Kind() == reflect.Ptr {
		reflectDataType = reflectDataType.Elem()
	}

	//2、获取字段
	for i := 0; i < reflectDataType.NumField(); i++ {
		field := reflectDataType.Field(i)

		// 字段名
		var filedName = field.Name
		// 字段的值
		filedValue := reflectDataValue.Field(i).Interface()

		//3、判断字段的标签
		if value, ok := field.Tag.Lookup("container"); ok {
			// 如果有json标签，则使用其定义的命名
			filedName = strings.ReplaceAll(value, ",omitempty", "")

			// 是否忽略空值
			if strings.Contains(value, "omitempty") {
				if filedValue == "" || filedValue == 0 {
					continue
				}
			}
		}

		// 拼接json
		resultStr += fmt.Sprintf("\"%s\":\"%v\"", filedName, filedValue)
		resultStr += ","

	}

	//4、拼接字符串
	resultStr += "}"
	// 去掉结尾的,号
	return strings.ReplaceAll(resultStr, ",}", "}")
}

func (q *queue) push(command Command) string {
	return q.Connector.Driver.Push(getBusContainer(command), nil, command.CorrelationId)
}

func (q *queue) pushOn(command Command, queue *string) string {
	return q.Connector.Driver.Push(getBusContainer(command), queue, command.CorrelationId)
}

func (q *queue) later(t *time.Time, command Command) string {
	return q.Connector.Driver.Later(t, getBusContainer(command), nil, command.CorrelationId)
}

func (q *queue) laterOn(t *time.Time, command Command, queue *string) string {
	return q.Connector.Driver.Later(t, getBusContainer(command), queue, command.CorrelationId)
}
