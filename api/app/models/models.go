package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"github.com/spf13/cast"
	"gorm.io/gorm"
	"reflect"
	"time"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/snowflake"
)

type BaseModel struct {
	ID string `gorm:"column:id;type:int8;primaryKey;" json:"id,omitempty"`
}

type CommonTimestampsField struct {
	CreatedAt *time.Time `gorm:"column:created_at;index;" json:"created_at,omitempty"`
	UpdatedAt *time.Time `gorm:"column:updated_at;index;" json:"updated_at,omitempty"`
}

type SoftDeleteTimestampField struct {
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index;" json:"-"`
}

func (b BaseModel) GetStringID() string {
	return cast.ToString(b.ID)
}

func (b *BaseModel) initID(tx *gorm.DB) (err error) {
	if b.ID == "" {
		b.ID = snowflake.GetStringID()
	}
	return nil
}

func (b *BaseModel) BeforeCreate(tx *gorm.DB) (err error) {
	return b.initID(tx)
}

func (b *BaseModel) BeforeSave(tx *gorm.DB) (err error) {
	return b.initID(tx)
}

type JsonArray []string

func (sa *JsonArray) Scan(value interface{}) error {
	if value == nil {
		*sa = JsonArray{}
		return nil
	}

	bytes, ok := value.([]byte)
	if !ok {
		return errors.New("failed to scan JsonArray type")
	}

	var arr []string
	if err := json.Unmarshal(bytes, &arr); err != nil {
		return err
	}
	*sa = arr
	return nil
}

func (sa JsonArray) Value() (driver.Value, error) {
	return json.Marshal(sa)
}

func Pluck(m interface{}, key string) (result []string) {
	result, err := helpers.Pluck(m, key)
	if err != nil {
		panic(err)
	}

	return
}

func FlatMap(arr interface{}, fn interface{}) interface{} {
	v := reflect.ValueOf(arr)
	f := reflect.ValueOf(fn)

	if v.Kind() != reflect.Slice {
		panic("arr must be a slice")
	}

	out := reflect.MakeSlice(reflect.SliceOf(reflect.TypeOf(fn).Out(0)), 0, 0)

	for i := 0; i < v.Len(); i++ {
		result := f.Call([]reflect.Value{v.Index(i)})
		if !result[0].IsValid() ||
			((result[0].Kind() == reflect.Interface || result[0].Kind() == reflect.Ptr) && result[0].IsNil()) {
			continue
		}
		out = reflect.Append(out, result[0])
	}
	return out.Interface()
}
