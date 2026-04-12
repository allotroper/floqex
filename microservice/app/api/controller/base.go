package controller

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"github.com/allotroper/floqex/microservice/core"
)

type Response struct {
	Status int         `json:"status"`
	Data   interface{} `json:"data"`
	Msg    string      `json:"message"`
}

const (
	ERROR   = 1
	SUCCESS = 0
)

func Result(status int, data interface{}, msg string, c *gin.Context) {
	if core.Config().App.Env == "debug" {
		fmt.Printf("Gin Response: Status: %d, Data: %v, Msg: %s\n", status, data, msg)
	}

	c.JSON(http.StatusOK, Response{
		status,
		data,
		msg,
	})
}

func Ok(c *gin.Context) {
	Result(SUCCESS, map[string]interface{}{}, "操作成功", c)
}

func Success(message string, c *gin.Context) {
	Result(SUCCESS, map[string]interface{}{}, message, c)
}

func SuccessData(data interface{}, message string, c *gin.Context) {
	Result(SUCCESS, data, message, c)
}

func Error(message string, data interface{}, c *gin.Context) {
	Result(ERROR, data, message, c)
}

func Fail(c *gin.Context) {
	Result(ERROR, map[string]interface{}{}, "操作失败", c)
}
