package define

import "encoding/json"

type Response struct {
	Status  int             `json:"status"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	ChatResponse
	AsrResponse
}

const RequestPost = "POST"
const RequestGet = "GET"

const (
	TypeVideo = 0
	TypeLive  = 1
	TypeText  = 2
)

var TrainMetaTypePrompt = map[int]string{
	TypeVideo: "video",
	TypeLive:  "live",
	TypeText:  "text",
}

const RequestSuccess = 0
const RequestFailed = 1

type ChatResponse struct {
	Answer string   `json:"answer"`
	Docs   []string `json:"docs"`
}

type AsrResponse struct {
	Text string `json:"text"`
}
