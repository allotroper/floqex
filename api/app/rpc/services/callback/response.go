package callback

import (
	"encoding/json"
	"github.com/spf13/cast"
	"github.com/allotroper/floqex/api/app/rpc/pb/server/callback"
)

func Success() (*callback.CommonResponse, error) {
	return &callback.CommonResponse{
		Status:  0,
		Message: "success",
		Data:    "",
	}, nil
}

func Error(err error) (*callback.CommonResponse, error) {
	return &callback.CommonResponse{
		Status:  1,
		Message: err.Error(),
		Data:    "",
	}, err
}

func Data(data interface{}) (*callback.CommonResponse, error) {
	d, _ := json.Marshal(data)
	return &callback.CommonResponse{
		Status:  0,
		Message: "success",
		Data:    cast.ToString(d),
	}, nil
}
