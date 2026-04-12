package timezone

import "time"

var loc *time.Location

// Init 根据 IANA 名称加载时区；失败或空名称时使用 UTC。
func Init(name string) {
	if name == "" {
		loc = time.UTC
		return
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
		return
	}
	loc = l
}

// Now 返回当前时间在已配置时区下的时间；未 Init 时为 UTC。
func Now() time.Time {
	if loc == nil {
		return time.Now().UTC()
	}
	return time.Now().In(loc)
}

// Location 返回当前使用的 *time.Location（可能为 nil，表示尚未 Init）。
func Location() *time.Location {
	return loc
}
