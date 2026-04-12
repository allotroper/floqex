package mail

import (
	"bytes"
	"embed"
	"html/template"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed templates/*.html
var templatesFS embed.FS

func RenderHTML(templateFile string, data any) (string, error) {
	tpl, err := template.New("base.html").ParseFS(
		templatesFS,
		"templates/base.html",
		"templates/"+templateFile,
	)
	if err != nil {
		if strings.Contains(err.Error(), "pattern matches no files") {
			_, thisFile, _, ok := runtime.Caller(0)
			if ok {
				dir := filepath.Dir(thisFile)
				basePath := filepath.Join(dir, "templates", "base.html")
				bodyPath := filepath.Join(dir, "templates", templateFile)
				if _, statErr := os.Stat(basePath); statErr == nil {
					if _, statErr2 := os.Stat(bodyPath); statErr2 == nil {
						if tpl2, err2 := template.New("base.html").ParseFiles(basePath, bodyPath); err2 == nil {
							tpl = tpl2
							err = nil
						} else {
							return "", err2
						}
					}
				}
			}
		}
		if err != nil {
			return "", err
		}
	}

	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
