package material

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

const maxPart = 64 << 20 // of an office document, unpacked

func part(archive *zip.Reader, name string) ([]byte, error) {
	file, err := archive.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxPart+1))
	if err == nil && len(raw) > maxPart {
		err = errors.New("this document is too large")
	}
	return raw, err
}

// paragraphs reads the text of office XML. split names an element that begins
// a new page.
func paragraphs(raw []byte, split string) ([]Page, error) {
	pages := []Page{{Number: 1}}
	var text strings.Builder
	reader := xml.NewDecoder(bytes.NewReader(raw))
	reader.Strict = false
	inText := 0
	flush := func() {
		pages[len(pages)-1].Text += text.String()
		text.Reset()
	}
	for {
		token, err := reader.Token()
		if err == io.EOF {
			flush()
			return pages, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case split:
				if flush(); len(pages) > 1 || strings.TrimSpace(pages[0].Text) != "" {
					pages = append(pages, Page{Number: len(pages) + 1})
				}
			case "t", "h":
				inText++
			case "p":
				if strings.Contains(t.Name.Space, "opendocument") {
					inText++
				}
			case "tab", "s", "tc", "table-cell":
				text.WriteByte(' ')
			case "br", "cr", "line-break":
				text.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText--
			case "h":
				inText--
				text.WriteByte('\n')
			case "p":
				if strings.Contains(t.Name.Space, "opendocument") {
					inText--
				}
				text.WriteByte('\n')
			}
		case xml.CharData:
			if inText > 0 {
				text.Write(t)
			}
		}
	}
}

func word(raw []byte) ([]Page, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	body, err := part(archive, "word/document.xml")
	if err != nil {
		return nil, err
	}
	// Word notes where pages ended when it last showed the document.
	pages, err := paragraphs(body, "lastRenderedPageBreak")
	if len(pages) == 1 {
		pages[0].Number = 0
	}
	return pages, err
}

func slides(raw []byte) ([]Page, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	names, err := slideOrder(archive)
	if err != nil {
		return nil, err
	}
	var pages []Page
	for i, name := range names {
		body, err := part(archive, name)
		if err != nil {
			continue
		}
		one, err := paragraphs(body, "")
		if err != nil {
			return nil, err
		}
		pages = append(pages, Page{i + 1, one[0].Text})
	}
	return pages, nil
}

// slideOrder returns the slides as people see them. Their file names keep the
// order in which they were made.
func slideOrder(archive *zip.Reader) ([]string, error) {
	var show struct {
		Slides []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sldIdLst>sldId"`
	}
	var links struct {
		List []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	for name, into := range map[string]any{"ppt/presentation.xml": &show, "ppt/_rels/presentation.xml.rels": &links} {
		raw, err := part(archive, name)
		if err == nil {
			err = xml.Unmarshal(raw, into)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	var names []string
	for _, slide := range show.Slides {
		for _, link := range links.List {
			if link.ID == slide.ID {
				names = append(names, strings.TrimPrefix(path.Join("/ppt", link.Target), "/"))
				if strings.HasPrefix(link.Target, "/") {
					names[len(names)-1] = link.Target[1:]
				}
			}
		}
	}
	return names, nil
}

func openDocument(raw []byte) ([]Page, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	body, err := part(archive, "content.xml")
	if err != nil {
		return nil, err
	}
	kind, _ := part(archive, "mimetype")
	if strings.Contains(string(kind), "presentation") {
		return paragraphs(body, "page")
	}
	pages, err := paragraphs(body, "soft-page-break")
	if len(pages) == 1 {
		pages[0].Number = 0
	}
	return pages, err
}

// Numbers writes pages as people do: "3, 5–7".
func Numbers(list []int) string {
	list = slices.Compact(slices.Sorted(slices.Values(list)))
	var parts []string
	for i := 0; i < len(list); {
		j := i
		for j+1 < len(list) && list[j+1] == list[j]+1 {
			j++
		}
		switch {
		case j == i:
			parts = append(parts, strconv.Itoa(list[i]))
		case j == i+1:
			parts = append(parts, strconv.Itoa(list[i]), strconv.Itoa(list[j]))
		default:
			parts = append(parts, fmt.Sprintf("%d–%d", list[i], list[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}
