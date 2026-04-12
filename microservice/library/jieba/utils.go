package jieba

import (
	"github.com/yanyiwu/gojieba"
)

var FileExtensionWords = []string{
	"mp4", "mp3", "avi", "wav", "pdf", "jpg", "jpeg", "png", "gif", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt", "zip",
	"rar", "7z", "gz", "tar", "exe", "dll", "so", "py", "go", "java", "c", "h", "cpp", "h", "hpp", "js", "ts", "json", "yaml",
	"yml", "md", "html", "css", "scss", "less", "xml", "xhtml", "htm", "xls", "xlsx", "ppt", "pptx", "doc", "docx", "odt", "ods",
	"odp", "odg", "odf", "odc", "odb", "odt", "ott", "odm", "ott", "ots", "otp",
}

func RemoveNoiseWords(jb *gojieba.Jieba) *gojieba.Jieba {
	for _, word := range FileExtensionWords {
		jb.RemoveWord(word)
	}
	return jb
}

func RemoveStrNoiseWords(str string) string {
	return filterRemoves(str, FileExtensionWords)
}
