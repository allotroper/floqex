package requests

import (
	"reflect"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"
)

type ValidatorFunc func(interface{}, *gin.Context) map[string][]string

func Validate(c *gin.Context, obj interface{}, handler ValidatorFunc) bool {

	if err := BindAll(c, obj); err != nil {
		if code := attachments.Status(err); code != 500 {
			c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": err.Error()})
			return false
		}
		response.BadRequest(c, err, "请求解析错误，请确认请求格式是否正确")
		return false
	}

	errs := handler(obj, c)

	if len(errs) > 0 {
		response.ValidationError(c, errs)
		return false
	}

	return true
}

func Validation(data interface{}, rules govalidator.MapData, messages govalidator.MapData) map[string][]string {
	opts := govalidator.Options{
		Data:          data,
		Rules:         rules,
		TagIdentifier: "valid",
		Messages:      messages,
	}
	return govalidator.New(opts).ValidateStruct()
}

func ValidateFile(c *gin.Context, data interface{},
	rules govalidator.MapData, messages govalidator.MapData) map[string][]string {
	opts := govalidator.Options{
		Request:       c.Request,
		Rules:         rules,
		Messages:      messages,
		TagIdentifier: "valid",
	}
	return govalidator.New(opts).Validate()
}

func BindAll(c *gin.Context, obj any) error {
	if hasTag(obj, "uri") {
		if err := c.ShouldBindUri(obj); err != nil {
			return err
		}
	}

	if hasTag(obj, "form") {
		if err := c.ShouldBindQuery(obj); err != nil {
			return err
		}
	}

	switch c.ContentType() {
	case gin.MIMEJSON:
		if hasTag(obj, "json") {
			if err := c.ShouldBindJSON(obj); err != nil {
				return err
			}
		}
	case gin.MIMEXML, gin.MIMEXML2:
		if hasTag(obj, "xml") {
			if err := c.ShouldBindXML(obj); err != nil {
				return err
			}
		}
	default:
		if hasTag(obj, "form") {
			if err := c.ShouldBind(obj); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasTag(obj any, tagKey string) bool {
	t := reflect.TypeOf(obj)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			ft := f.Type
			if ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && hasTag(reflect.New(ft).Interface(), tagKey) {
				return true
			}
		}
		if _, ok := f.Tag.Lookup(tagKey); ok {
			return true
		}
	}
	return false
}
