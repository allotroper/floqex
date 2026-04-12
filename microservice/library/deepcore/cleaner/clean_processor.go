package cleaner

import (
	"regexp"
	"strings"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
)

func Clean(text string, processRule knowledge.ProcessRule) string {
	// Default clean
	// Remove invalid symbols
	text = strings.ReplaceAll(text, "<|", "<")
	text = strings.ReplaceAll(text, "|>", ">")

	// Remove control characters
	reControlChars := regexp.MustCompile(`[\x00-\x08\x0B\x0C\x0E-\x1F\x7F\xEF\xBF\xBE]`)
	text = reControlChars.ReplaceAllString(text, "")

	// Remove Unicode U+FFFE
	text = strings.ReplaceAll(text, "\uFFFE", "")

	preProcessingRules := processRule.Rules.PreProcessingRules
	for _, rule := range preProcessingRules {
		if rule.Rule == "remove_extra_spaces" && rule.Enable {
			// Remove extra spaces
			text = regexp.MustCompile(`\n{3,}`).ReplaceAllString(text, "\n\n")
			reExtraSpaces := regexp.MustCompile(`[ \t\f\r\x20\x{00A0}\x{1680}\x{180E}\x{2000}-\x{200A}\x{202F}\x{205F}\x{3000}]{2,}`)
			text = reExtraSpaces.ReplaceAllString(text, " ")
		} else if rule.Rule == "remove_urls_emails" && rule.Enable {
			// Remove email
			reEmail := regexp.MustCompile(`([a-zA-Z0-9_.+-]+@[a-zA-Z0-9-]+\.[a-zA-Z0-9-.]+)`)
			text = reEmail.ReplaceAllString(text, "")

			// Remove URL
			reURL := regexp.MustCompile(`https?://[^\s]+`)
			text = reURL.ReplaceAllString(text, "")
		}
	}

	return text
}

func RemoveLeadingSymbols(text string) string {
	pattern := `^[[:space:]"#$%&'()*+,\-./:;<=>?@^_` + "`" + `~]+`
	re := regexp.MustCompile(pattern)
	return re.ReplaceAllString(text, "")
}
