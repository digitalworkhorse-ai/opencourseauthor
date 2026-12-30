package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"strings"
	"text/template"
)

// SCORM 1.2, because every learning platform with SCORM reads it. The
// identifiers of the item stay the same, so that a new version of an exercise
// keeps the results.
var scormManifest = template.Must(template.New("").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<manifest identifier="OCA-{{.ID}}" version="1.0" xmlns="http://www.imsproject.org/xsd/imscp_rootv1p1p2" xmlns:adlcp="http://www.adlnet.org/xsd/adlcp_rootv1p2">
  <metadata><schema>ADL SCORM</schema><schemaversion>1.2</schemaversion></metadata>
  <organizations default="ORG">
    <organization identifier="ORG">
      <title>{{.Title}}</title>
      <item identifier="ITEM" identifierref="EXERCISE"><title>{{.Title}}</title></item>
    </organization>
  </organizations>
  <resources>
    <resource identifier="EXERCISE" type="webcontent" adlcp:scormtype="sco" href="index.html"><file href="index.html"/></resource>
  </resources>
</manifest>
`))

// writeScorm writes the web page of the exercise as a SCORM package. It needs
// the lock.
func (s *Server) writeScorm(w io.Writer) error {
	if s.pkg == nil {
		return errNoPackage
	}
	report, err := frameFiles.ReadFile("frame/scorm.js")
	if err != nil {
		return err
	}
	title := html.UnescapeString(s.pkg.Manifest.Title) // the H5P editor escapes it
	if strings.TrimSpace(title) == "" {
		title = "Exercise" // some platforms refuse an empty title
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(title)); err != nil {
		return err
	}
	archive := zip.NewWriter(w)
	manifest, err := archive.Create("imsmanifest.xml") // must be the first level of the package
	if err == nil {
		id := fmt.Sprintf("%X", sha256.Sum256([]byte(title)))[:16]
		err = scormManifest.Execute(manifest, map[string]string{"ID": id, "Title": escaped.String()})
	}
	if err != nil {
		return err
	}
	page, err := archive.Create("index.html")
	if err == nil {
		err = s.writePage(page, report)
	}
	if err != nil {
		return err
	}
	return archive.Close()
}
