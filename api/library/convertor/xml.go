package convertor

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
)

// ConvertXML converts an XML file to text.
func ConvertXML(r io.Reader) (string, map[string]string, error) {
	meta := make(map[string]string)
	cleanXML, err := Tidy(r, true)
	if err != nil {
		return "", nil, fmt.Errorf("tidy error: %v", err)
	}
	result, err := XMLToText(bytes.NewReader(cleanXML), []string{}, []string{}, true, true)
	if err != nil {
		return "", nil, fmt.Errorf("error from XMLToText: %v", err)
	}
	return result, meta, nil
}

type Relationships struct {
	XMLName       xml.Name       `xml:"Relationships"`
	Relationships []Relationship `xml:"Relationship"`
}

type Relationship struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
}

// XMLToText converts XML to plain text given how to treat elements.
func XMLToText(r io.Reader, breaks []string, skip []string, strict bool, fileSave bool) (string, error) {
	return xmlToText(r, breaks, skip, strict, fileSave, math.MaxInt)
}

// A DOCX preview requests one extra byte to detect truncation across parts.
func xmlToText(r io.Reader, breaks []string, skip []string, strict bool, fileSave bool, limit int) (string, error) {
	var result []byte

	replaces := map[string]string{}
	replacesCount := map[string]int{}
	if fileSave {
		replaces = map[string]string{"drawing": "media", "imagedata": "embeddings"}
	}
	fileFlag := false

	dec := xml.NewDecoder(io.LimitReader(r, maxBytes))
	dec.Strict = strict
	for len(result) < limit {
		t, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return "", err
		}

		switch v := t.(type) {
		case xml.CharData:
			if string(v) != "false" && !fileFlag {
				result = append(result, v[:min(len(v), limit-len(result))]...)
			}

			if fileFlag {
				fileFlag = false
			}
		case xml.StartElement:
			for _, breakElement := range breaks {
				if v.Name.Local == breakElement {
					result = append(result, '\n')
				}
			}
			for _, skipElement := range skip {
				if v.Name.Local == skipElement {
					depth := 1
					for {
						t, err := dec.Token()
						if err != nil {
							// An io.EOF here is actually an error.
							return "", err
						}

						switch t.(type) {
						case xml.StartElement:
							depth++
						case xml.EndElement:
							depth--
						}

						if depth == 0 {
							break
						}
					}
				}
			}

			for e, n := range replaces {
				if v.Name.Local == e {
					if _, exist := replacesCount[e]; !exist {
						replacesCount[e] = 0
					}
					result = fmt.Appendf(result, "[[%s:%d]]", n, replacesCount[e])
					replacesCount[e]++
				}
			}
			if v.Name.Local == "imagedata" {
				fileFlag = true
			} else if fileSave && v.Name.Local == "blip" {
				for _, attr := range v.Attr {
					if strings.HasPrefix(attr.Value, "rId") {
						result = bytes.ReplaceAll(result, fmt.Appendf(nil, "[[media:%d]]", replacesCount["drawing"]-1), fmt.Appendf(nil, "[[media:%s]]", attr.Value))
					}
				}
			} else if fileSave && (v.Name.Local == "oleObject" || v.Name.Local == "OLEObject") {
				for _, attr := range v.Attr {
					if strings.HasPrefix(attr.Value, "rId") {
						result = bytes.ReplaceAll(result, fmt.Appendf(nil, "[[embeddings:%d]]", replacesCount["imagedata"]-1), fmt.Appendf(nil, "[[embeddings:%s]]", attr.Value))
					}
				}
			}
		}
	}
	return string(result), nil
}

// XMLToMap converts XML to a nested string map.
func XMLToMap(r io.Reader) (map[string]string, error) {
	m := make(map[string]string)
	dec := xml.NewDecoder(io.LimitReader(r, maxBytes))
	var tagName string
	for {
		t, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}

		switch v := t.(type) {
		case xml.StartElement:
			tagName = string(v.Name.Local)
		case xml.CharData:
			m[tagName] = string(v)
		}
	}
	return m, nil
}

func XMLToRelationships(r io.Reader) (map[string]map[string]string, error) {
	var rels Relationships
	if err := xml.NewDecoder(r).Decode(&rels); err != nil {
		return nil, fmt.Errorf("parser rels XML error: %v", err)
	}

	result := make(map[string]map[string]string)
	for _, rel := range rels.Relationships {
		t := path.Base(rel.Type)
		switch t {
		case "image":
			if result["media"] == nil {
				result["media"] = make(map[string]string)
			}
			result["media"][rel.Target] = rel.ID
		case "oleObject":
			if result["embeddings"] == nil {
				result["embeddings"] = make(map[string]string)
			}
			result["embeddings"][rel.Target] = rel.ID
		}
	}
	return result, nil
}
