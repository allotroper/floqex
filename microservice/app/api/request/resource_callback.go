package request

type DecorationCallbackApiParams struct {
	TaskId     string `json:"task_id" form:"task_id"`
	GroupId    int    `json:"group_id" form:"group_id"`
	Status     int    `json:"status" form:"status"`
	StatusMask int    `json:"status_mask" form:"status_mask"`
	StatusHd   int    `json:"status_hd" form:"status_hd"`
	FileName   string `json:"file_name" form:"file_name"`
}

type MetaCallbackApiParams struct {
	TaskId   string `json:"task_id" form:"task_id"`
	Status   int    `json:"status" form:"status"`
	FileName string `json:"file_name" form:"file_name"`
}

type CartoonCallbackApiParams struct {
	TaskId   string `json:"task_id" form:"task_id"`
	Status   int    `json:"status" form:"status"`
	SavePath string `json:"save_path" form:"save_path"`
}
