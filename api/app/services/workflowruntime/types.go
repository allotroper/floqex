// Package workflowruntime runs published snapshots without starting a chat
// session or dispatching a separate background request.
package workflowruntime

import (
	"errors"

	"github.com/allotroper/floqex/api/app/services/attachments"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

var (
	ErrConfiguration = errors.New("工作流或发布版本不可用，请检查配置和发布状态")
	ErrRun           = errors.New("工作流未能成功返回结果")
)

// Only declarations are exposed. Defaults and graph configuration stay private.
type Field struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Required   bool   `json:"required"`
	HasDefault bool   `json:"has_default,omitempty"`
}

// FileField is advertised separately from ordinary tool arguments. Its
// capabilities come from the readers in the published graph.
type FileField struct {
	Field
	AcceptsImages bool `json:"accepts_images,omitempty"`
	AcceptsFiles  bool `json:"accepts_files,omitempty"`
}

type Spec struct {
	AcceptsImages    bool    `json:"accepts_images,omitempty"`
	AcceptsFiles     bool    `json:"accepts_files,omitempty"`
	AcceptsDocuments bool    `json:"accepts_documents,omitempty"`
	AppID            string  `json:"app_id"`
	VersionID        string  `json:"version_id"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	Inputs           []Field `json:"inputs"`
	Outputs          []Field `json:"outputs"`
	Writes           bool    `json:"writes"`
}

// Request contains the server-authenticated principal. For API calls UserID
// is the key and MemberID identifies the member used for skill access.
type Request struct {
	LoadImages                                                                   llm.ImageLoader          `json:"-"`
	ImageAccess                                                                  *attachments.ImageAccess `json:"-"`
	ImageIDs                                                                     []string                 `json:"image_ids,omitempty"`
	LoadFiles                                                                    *attachments.FileAccess  `json:"-"`
	FileIDs                                                                      []string                 `json:"file_ids,omitempty"`
	DocumentIDs                                                                  []string                 `json:"document_ids,omitempty"`
	WorkspaceID, AppID, VersionID, UserID, MemberID, ConversationID, RunID, Text string
	Inputs                                                                       map[string]any
	MemoryScope                                                                  string
	SkillVersions                                                                map[string]string
}

type Result struct {
	Text   string         `json:"text"`
	Fields map[string]any `json:"fields,omitempty"`
}
