package str

import (
	"github.com/gertd/go-pluralize"
	"github.com/iancoleman/strcase"
	"path/filepath"
	"strings"
)

// Plural user -> users
func Plural(word string) string {
	return pluralize.NewClient().Plural(word)
}

// Singular users -> user
func Singular(word string) string {
	return pluralize.NewClient().Singular(word)
}

// Snake TopicComment -> topic_comment
func Snake(s string) string {
	return strcase.ToSnake(s)
}

// Camel topic_comment -> TopicComment
func Camel(s string) string {
	return strcase.ToCamel(s)
}

// LowerCamel TopicComment -> topicComment
func LowerCamel(s string) string {
	return strcase.ToLowerCamel(s)
}

// UpperCamel topic_comment -> TopicComment
func UpperCamel(s string) string {
	return strcase.ToCamel(s)
}

func ParentFolderName(filePath string) string {
	parts := strings.Split(filepath.Dir(filePath), string(filepath.Separator))
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}

	return ""
}

func TruncateString(s string, limit int) string {
	if len(s) > limit {
		return s[:limit] + "..."
	}
	return s
}
