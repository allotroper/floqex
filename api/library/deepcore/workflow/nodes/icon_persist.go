package nodes

import (
	"reflect"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
)

func StripNodeIconSvg(n base.WorkflowNode) {
	setEmbeddedIconSvg(n, "")
}

func HydrateNodeIconSvg(n base.WorkflowNode) {
	setEmbeddedIconSvg(n, "")
	slug := embeddedSlug(n)
	if slug == "" {
		return
	}
	if svg := icons.ForSlug(slug); svg != "" {
		setEmbeddedIconSvg(n, svg)
	}
}

func setEmbeddedIconSvg(n base.WorkflowNode, svg string) {
	v := reflect.ValueOf(n)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return
	}
	nf := v.FieldByName("Node")
	if !nf.IsValid() {
		return
	}
	icon := nf.FieldByName("IconSvg")
	if !icon.IsValid() || !icon.CanSet() {
		return
	}
	icon.SetString(svg)
}

func embeddedSlug(n base.WorkflowNode) string {
	v := reflect.ValueOf(n)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return ""
	}
	v = v.Elem()
	nf := v.FieldByName("Node")
	if !nf.IsValid() {
		return ""
	}
	sf := nf.FieldByName("Slug")
	if !sf.IsValid() {
		return ""
	}
	switch x := sf.Interface().(type) {
	case constant.NodeObjectSlug:
		return string(x)
	case string:
		return x
	default:
		return ""
	}
}
