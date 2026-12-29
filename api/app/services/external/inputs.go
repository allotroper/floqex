package external

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
)

type InputField = workflowruntime.FileField
type InputError = workflowruntime.InputError

type Agent struct {
	FileLimits    *attachments.FileLimits  `json:"file_limits,omitempty"`
	AcceptsFiles  bool                     `json:"accepts_files,omitempty"`
	ImageLimits   *attachments.ImageLimits `json:"image_limits,omitempty"`
	AcceptsImages bool                     `json:"accepts_images,omitempty"`
	apikey.App
	Stream       bool         `json:"stream"`
	Async        bool         `json:"async,omitempty"`
	IncludeSteps *bool        `json:"include_steps,omitempty"`
	InputFields  []InputField `json:"input_fields,omitempty"`
}

func PublishedAgents(db *gorm.DB, workspaceID string, ids []string) ([]Agent, error) {
	rows, err := apikey.PublishedReleases(db, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	agents := make([]Agent, len(rows))
	imagesEnabled := attachments.Enabled(db, workspaceID)
	var fileLimits *attachments.FileLimits
	if imagesEnabled && len(rows) > 0 {
		fileLimits = attachments.LimitsForFiles(db)
	}
	for i, row := range rows {
		agents[i].App = row.App
		// A malformed release must not block managing or revoking keys.
		if row.Mode == core_app.AppModeHarness {
			var config harnessconfig.Config
			if json.Unmarshal([]byte(row.HarnessSnapshot), &config) == nil && !(config.Stream && config.Async) {
				agents[i].AcceptsImages = imagesEnabled && config.AcceptsImages()
				agents[i].AcceptsFiles = fileLimits != nil && config.AcceptsFiles()
				agents[i].Stream = config.Stream
				agents[i].Async = config.Async
				agents[i].IncludeSteps = config.IncludeSteps
			}
		} else if start, err := workflowruntime.PublishedStart(row.OverrideConfigs); err == nil {
			agents[i].AcceptsImages = imagesEnabled && start.AcceptsImages
			agents[i].AcceptsFiles = fileLimits != nil && start.AcceptsFiles
			agents[i].Stream = start.Stream
			agents[i].Async = start.Async
			for _, f := range start.Fields {
				agents[i].InputFields = append(agents[i].InputFields, InputField{Field: f.Field})
			}
			for _, f := range start.FileFields {
				f.AcceptsImages = f.AcceptsImages && agents[i].AcceptsImages
				f.AcceptsFiles = f.AcceptsFiles && agents[i].AcceptsFiles
				agents[i].InputFields = append(agents[i].InputFields, f)
			}
		}
		if agents[i].AcceptsFiles || agents[i].AcceptsImages {
			agents[i].FileLimits = fileLimits
		}
		if agents[i].AcceptsImages {
			agents[i].ImageLimits = attachments.Limits()
		}
	}
	return agents, nil
}

func parseInputs(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil, InputError("inputs 必须是 JSON 对象")
	}
	values := make(map[string]any)
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, InputError("请检查 inputs 字段名")
		}
		if _, duplicate := values[name]; duplicate {
			return nil, InputError(fmt.Sprintf("inputs 中的字段 %.80q 重复", name))
		}
		var value any
		if d.Decode(&value) != nil {
			return nil, InputError("请检查 inputs 字段值")
		}
		values[name] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, InputError("请检查 inputs 对象")
	}
	return values, nil
}
