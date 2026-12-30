package workflowruntime

import (
	"fmt"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"gorm.io/gorm"
)

// Multiple readers may use different parts of the same list.
type fileReaders map[base.AttachmentSource]FileField

func (readers fileReaders) add(source *base.AttachmentSource, reader *file_read.Node) {
	if source == nil || reader.IsDisabled() {
		return
	}
	field := readers[*source]
	field.AcceptsImages = field.AcceptsImages || reader.ReadsImages()
	field.AcceptsFiles = field.AcceptsFiles || reader.ReadsFiles()
	readers[*source] = field
}

func (readers fileReaders) addImage(source base.AttachmentSource) {
	field := readers[source]
	field.AcceptsImages = true
	readers[source] = field
}

func (readers fileReaders) bound(id string, fields []FileField) []FileField {
	bound := fields[:0]
	for _, field := range fields {
		if access, ok := readers[base.AttachmentSource{NodeID: id, Field: field.Name}]; ok {
			access.Field = field.Field
			bound = append(bound, access)
		}
	}
	return bound
}

func graphFileFields(g *workflow.Graph) []FileField {
	var fields []FileField
	var id string
	readers := make(fileReaders)
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *start.Node:
			id = n.ID
			for _, input := range n.Declarations() {
				if input.Type.IsFile() {
					fields = append(fields, FileField{Field: Field{Name: input.Name, Type: string(input.Type)}})
				}
			}
		case *file_read.Node:
			readers.add(n.AttachmentSource, n)
		case *knowledge_base.Node:
			if source := n.ImageQuerySource; n.SearchesImages() && source != nil {
				readers.addImage(*source)
			}
		}
	}
	return readers.bound(id, fields)
}

type filePositions struct {
	images, files []int
}

// An omitted field is unambiguous only for a single bound parameter.
// Preserve original turn ordinals, including when images and files interleave.
func selectFileInputs(fields []FileField, in attachments.Inputs) (map[string]filePositions, error) {
	selected := make(map[string]filePositions)
	byName := make(map[string]FileField, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	for i, item := range in {
		name := item.Field
		if name == "" && len(fields) == 1 {
			name = fields[0].Name
		}
		if name == "" && len(fields) > 1 {
			return nil, InputError(fmt.Sprintf("请为 attachments[%d] 指定 field，选择开始节点的文件参数", i))
		}
		group := selected[name]
		if name != "" {
			f, ok := byName[name]
			if !ok {
				return nil, InputError(fmt.Sprintf("attachments[%d].field 未绑定附件读取节点", i))
			}
			if f.Type == string(constant.ParameterTypeFile) && len(group.images)+len(group.files) > 0 {
				return nil, InputError(fmt.Sprintf("单文件参数 %.80q 只能接收一个附件", name))
			}
			if item.Type == "image" && !f.AcceptsImages || item.Type != "image" && !f.AcceptsFiles {
				return nil, InputError(fmt.Sprintf("文件参数 %.80q 不支持所选附件类型", name))
			}
		}
		if item.Type == "image" {
			group.images = append(group.images, i+1)
		} else {
			group.files = append(group.files, i+1)
		}
		selected[name] = group
	}
	return selected, nil
}

type turnAccess struct {
	images *attachments.ImageAccess
	files  *attachments.FileAccess
}

// BindTurnAttachments validates all file inputs before admission.
func BindTurnAttachments(db *gorm.DB, g *workflow.Graph, run attachments.Run, in attachments.Inputs) error {
	return BindTurnAttachmentsTx(db, db, g, run, in)
}

// BindTurnAttachmentsTx checks providers in the conversation transaction.
// File access keeps the outer DB for reads after commit.
func BindTurnAttachmentsTx(tx, db *gorm.DB, g *workflow.Graph, run attachments.Run, in attachments.Inputs) error {
	s, err := attachmentSources(g)
	if err != nil {
		return err
	}
	selected, err := selectFileInputs(graphFileFields(g), in)
	if err != nil {
		return err
	}
	var legacy turnAccess
	if positions, ok := selected[""]; ok {
		legacy.images, legacy.files = attachments.WorkflowAccess(db, run, positions.images, positions.files)
	} else {
		s.fields = make(map[string]turnAccess, len(selected))
		for name, positions := range selected {
			images, files := attachments.WorkflowAccess(db, run, positions.images, positions.files)
			s.fields[name] = turnAccess{images, files}
		}
	}
	if err = s.bindImages(tx, g, run.WorkspaceID, legacy.images, nil); err != nil {
		return err
	}
	return s.bindFiles(g, legacy.files)
}

// Agent bindings forward a whole kind of attachment and carry no parameter
// name. Never broadcast one grant to multiple independent file parameters.
func forwardingTarget(fields []FileField, images bool) *FileField {
	var target *FileField
	for i, field := range fields {
		if images && !field.AcceptsImages || !images && !field.AcceptsFiles {
			continue
		}
		if target != nil {
			return nil
		}
		target = &fields[i]
	}
	return target
}

func (s *Start) checkForwarding(in Request) error {
	if len(s.FileFields) == 0 {
		return nil
	}
	counts := map[string]int{}
	for _, grant := range []struct {
		images, enabled bool
		count           int
	}{
		{true, in.ImageAccess != nil || in.LoadImages != nil, len(in.ImageIDs)},
		{false, in.LoadFiles != nil, len(in.FileIDs) + len(in.DocumentIDs)},
	} {
		if !grant.enabled {
			continue
		}
		target := forwardingTarget(s.FileFields, grant.images)
		if target == nil {
			return InputError("转交附件时需要唯一匹配的文件参数")
		}
		counts[target.Name] += grant.count
		if target.Type == string(constant.ParameterTypeFile) && (grant.count == 0 || counts[target.Name] > 1) {
			return InputError(fmt.Sprintf("单文件参数 %.80q 只能接收一个附件", target.Name))
		}
	}
	return nil
}
