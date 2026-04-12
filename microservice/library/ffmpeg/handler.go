package ffmpeg

import (
	"bytes"
	"fmt"
	fmp "github.com/u2takey/ffmpeg-go"
	"os"
	"path/filepath"
	"github.com/allotroper/floqex/microservice/core"
)

func GetFrames(videoPath string, seconds int) (imgData *bytes.Buffer, err error) {
	videoPath = filepath.Join(core.Config().Storage.LocalPath, videoPath)
	srcBuf := bytes.NewBuffer(nil)
	err = fmp.Input(videoPath).Filter("select", fmp.Args{fmt.Sprintf("gte(n,%d)", seconds)}).
		Output("pipe:", fmp.KwArgs{"vframes": 1, "format": "image2", "vcodec": "mjpeg"}).
		WithOutput(srcBuf, os.Stdout).
		Run()

	if err != nil {
		return nil, err
	}
	return srcBuf, nil
}
