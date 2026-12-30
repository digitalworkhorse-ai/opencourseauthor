package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"mime"
	"path"
	"regexp"
	"strings"
	"text/template"
)

// SCORM 1.2 is the usual one, because every learning platform with SCORM reads
// it. Some ask for SCORM 2004, so that exists too. The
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
    <resource identifier="EXERCISE" type="webcontent" adlcp:scormtype="sco" href="index.html"><file href="index.html"/>{{range .Files}}<file href="{{.}}"/>{{end}}</resource>
  </resources>
</manifest>
`))

var scorm2004Manifest = template.Must(template.New("").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<manifest identifier="OCA-{{.ID}}" version="1.0" xmlns="http://www.imsglobal.org/xsd/imscp_v1p1" xmlns:adlcp="http://www.adlnet.org/xsd/adlcp_v1p3" xmlns:adlseq="http://www.adlnet.org/xsd/adlseq_v1p3" xmlns:adlnav="http://www.adlnet.org/xsd/adlnav_v1p3" xmlns:imsss="http://www.imsglobal.org/xsd/imsss">
  <metadata><schema>ADL SCORM</schema><schemaversion>2004 3rd Edition</schemaversion></metadata>
  <organizations default="ORG">
    <organization identifier="ORG">
      <title>{{.Title}}</title>
      <item identifier="ITEM" identifierref="EXERCISE"><title>{{.Title}}</title>
        <imsss:sequencing><imsss:deliveryControls completionSetByContent="true" objectiveSetByContent="true"/></imsss:sequencing>
      </item>
      <imsss:sequencing><imsss:controlMode choice="true" flow="true"/></imsss:sequencing>
    </organization>
  </organizations>
  <resources>
    <resource identifier="EXERCISE" type="webcontent" adlcp:scormType="sco" href="index.html"><file href="index.html"/>{{range .Files}}<file href="{{.}}"/>{{end}}</resource>
  </resources>
</manifest>
`))

func (s *Server) writeScorm(w io.Writer) error { return s.writePackage(w, scormManifest, "") }
func (s *Server) writeScorm2004(w io.Writer) error {
	return s.writePackage(w, scorm2004Manifest, "window.scorm2004 = true;\n")
}

// writePackage writes the web page of the exercise as a SCORM package. It needs
// the lock.
func (s *Server) writePackage(w io.Writer, form *template.Template, setup string) error {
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
	// Pictures, sound and videos are files of their own, so there is no limit for
	// their size and a video starts before all of it has arrived.
	files, beside := s.besidePage(func(string) bool { return true })
	archive := zip.NewWriter(w)
	manifest, err := archive.Create("imsmanifest.xml") // must be the first level of the package
	if err == nil {
		id := fmt.Sprintf("%X", sha256.Sum256([]byte(title)))[:16]
		err = form.Execute(manifest, map[string]any{"ID": id, "Title": escaped.String(), "Files": files})
	}
	if err != nil {
		return err
	}
	return s.finishPackage(archive, append([]byte(setup), report...), beside)
}

// besidePage names the files of the content that are not part of the page.
func (s *Server) besidePage(apart func(name string) bool) (files []string, beside map[string]string) {
	beside = map[string]string{}
	for name := range s.pkg.UsedFiles() {
		if apart(name) {
			file := fmt.Sprintf("files/%d%s", len(files)+1, safeEnding(name))
			files = append(files, file)
			beside["content/"+name] = file
		}
	}
	return files, beside
}

// finishPackage adds these files and the page.
func (s *Server) finishPackage(archive *zip.Writer, last []byte, beside map[string]string) error {
	for name, open := range s.pkg.UsedFiles() {
		file := beside["content/"+name]
		if file == "" {
			continue
		}
		if err := addFile(archive, file, open); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	page, err := archive.Create("index.html")
	if err == nil {
		err = s.writePage(page, last, beside)
	}
	if err != nil {
		return err
	}
	return archive.Close()
}

// largePage says whether the exercise is too large for one web page. It needs
// the lock.
func (s *Server) largePage() bool {
	if s.pkg == nil {
		return false
	}
	var size int64
	for _, open := range s.pkg.UsedFiles() {
		if file, err := open(); err == nil {
			n, _ := io.Copy(io.Discard, io.LimitReader(file, maxPage-size+1))
			file.Close()
			if size += n; size > maxPage-(20<<20) { // room for the libraries
				return true
			}
		}
	}
	return false
}

// writeLargePage writes the web page with its videos and recordings as files of
// their own. They play from the disk too. Pictures stay in the page, because
// some exercises may not read them from there.
func (s *Server) writeLargePage(w io.Writer) error {
	if s.pkg == nil {
		return errNoPackage
	}
	_, beside := s.besidePage(func(name string) bool {
		kind := mime.TypeByExtension(path.Ext(name))
		return strings.HasPrefix(kind, "video/") || strings.HasPrefix(kind, "audio/")
	})
	return s.finishPackage(zip.NewWriter(w), nil, beside)
}

var ending = regexp.MustCompile(`^\.[a-z0-9]{1,5}$`)

func safeEnding(name string) string {
	if found := strings.ToLower(path.Ext(name)); ending.MatchString(found) {
		return found
	}
	return ""
}

// addFile does not compress, because pictures and videos are compressed already.
func addFile(archive *zip.Writer, name string, open func() (io.ReadCloser, error)) error {
	from, err := open()
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err == nil {
		_, err = io.Copy(to, from)
	}
	return err
}
