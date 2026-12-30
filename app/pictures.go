package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Pictures come from Wikimedia Commons, because everything there may be used
// freely and the author and license can be read by a program.
const (
	commonsAPI  = "https://commons.wikimedia.org/w/api.php"
	commonsName = "OpenCourseAuthor (https://opencourseauthor.com)"

	previewWidth = 330 // Wikimedia makes only certain sizes
	pictureWidth = 1280
	maxPicture   = 20 << 20
)

// commons finds pictures and remembers what it found, so that the page can
// name a picture but never an address.
type commons struct {
	api, name string
	client    http.Client
	mu        sync.Mutex
	found     map[string]picture
}

func newCommons() *commons {
	return &commons{api: commonsAPI, name: commonsName, client: http.Client{Timeout: 25 * time.Second}, found: map[string]picture{}}
}

type picture struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	License string `json:"license"` // as people write it
	Preview string `json:"preview"` // data URL
	Page    string `json:"-"`
	code    string // as H5P stores it
	version string
	small   string
	large   string
}

type commonsPage struct {
	Index     int
	Title     string
	ImageInfo []struct {
		Width                               int
		Mime, URL, ThumbURL, DescriptionURL string
		ExtMetadata                         map[string]struct{ Value any }
	}
}

var errNoPicture = errors.New("no picture was found")

// get asks again after a moment if there were too many requests.
func (c *commons) get(ctx context.Context, address string) ([]byte, string, error) {
	for try := 1; ; try++ {
		data, kind, wait, err := c.request(ctx, address)
		if wait == 0 || try == 4 {
			return data, kind, err
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *commons) request(ctx context.Context, address string) (data []byte, kind string, wait time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", 0, err
	}
	if runtime.GOOS != "js" { // browsers do not allow it
		req.Header.Set("User-Agent", c.name)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", 0, errors.New("Wikimedia Commons cannot be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		wait = time.Duration(min(max(seconds, 1), 5)) * time.Second
		return nil, "", wait, errors.New("Wikimedia Commons is busy")
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxPicture+1))
	if err != nil || resp.StatusCode != http.StatusOK || len(data) > maxPicture {
		return nil, "", 0, fmt.Errorf("Wikimedia Commons answers with %d", resp.StatusCode)
	}
	if bytes.HasPrefix(data, []byte(`{"error"`)) { // also comes with status 200
		return nil, "", 2 * time.Second, errors.New("Wikimedia Commons is busy")
	}
	kind, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, kind, 0, nil
}

var (
	tags       = regexp.MustCompile(`<[^>]*>`)
	ccLicense  = regexp.MustCompile(`^cc-(by|by-sa)-(\d\.\d)(-|$)`)
	pictureEnd = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif"}
)

// licenseCode returns nothing for licenses that H5P cannot store.
func licenseCode(name string) (code, version string) {
	name = strings.ToLower(name)
	switch cc := ccLicense.FindStringSubmatch(name); {
	case cc != nil:
		return "CC " + strings.ToUpper(cc[1]), cc[2]
	case name == "cc0" || strings.HasPrefix(name, "cc-zero"):
		return "CC0 1.0", ""
	case name == "pd" || strings.HasPrefix(name, "pd-"):
		return "CC PDM", ""
	}
	return "", ""
}

// search returns up to count pictures, the best one first, without previews.
func (c *commons) search(ctx context.Context, words string, count int) ([]picture, error) {
	query := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "origin": {"*"},
		"generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"20"}, "gsrsearch": {words + " filetype:bitmap|drawing"},
		"prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata"}, "iiurlwidth": {fmt.Sprint(previewWidth)},
		"iiextmetadatafilter": {"Artist|License|LicenseShortName|ObjectName"},
	}
	data, _, err := c.get(ctx, c.api+"?"+query.Encode())
	if err != nil {
		return nil, err
	}
	var answer struct{ Query struct{ Pages []commonsPage } }
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, errors.New("Wikimedia Commons cannot be reached")
	}
	pages := answer.Query.Pages
	slices.SortFunc(pages, func(a, b commonsPage) int { return a.Index - b.Index })
	list := []picture{}
	for _, page := range pages {
		if len(page.ImageInfo) == 0 || len(list) == count {
			continue
		}
		info := page.ImageInfo[0]
		about := func(name string) string {
			value, _ := info.ExtMetadata[name].Value.(string)
			return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(value, " "))), " ")
		}
		p := picture{ID: page.Title, Title: about("ObjectName"), Author: about("Artist"), License: about("LicenseShortName"), Page: info.DescriptionURL, small: info.ThumbURL, large: info.URL}
		p.code, p.version = licenseCode(about("License"))
		drawing := info.Mime == "image/svg+xml"
		if p.code == "" || p.small == "" || !drawing && pictureEnd[info.Mime] == "" {
			continue
		}
		if drawing || info.Width > pictureWidth { // drawings are turned into pictures
			p.large = strings.Replace(p.small, fmt.Sprintf("/%dpx-", previewWidth), fmt.Sprintf("/%dpx-", pictureWidth), 1)
		}
		if p.Title == "" {
			p.Title = strings.TrimPrefix(page.Title, "File:")
		}
		if letters := []rune(p.Author); len(letters) > 120 {
			p.Author = string(letters[:120]) + "…"
		}
		list = append(list, p)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.found) > 500 {
		clear(c.found)
	}
	for _, p := range list {
		c.found[p.ID] = p
	}
	return list, nil
}

// previews loads the small pictures, a few at a time.
func (c *commons) previews(ctx context.Context, list []picture) []picture {
	var wait sync.WaitGroup
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second) // better a few than none
	defer cancel()
	slots := make(chan bool, 3)
	for i := range list {
		wait.Go(func() {
			slots <- true
			defer func() { <-slots }()
			if data, kind, err := c.get(ctx, list[i].small); err == nil && pictureEnd[kind] != "" {
				list[i].Preview = "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
			}
		})
	}
	wait.Wait()
	return slices.DeleteFunc(list, func(p picture) bool { return p.Preview == "" })
}

// load returns the picture and what H5P stores with it.
func (c *commons) load(ctx context.Context, p picture) (ending string, data []byte, copyright map[string]any, err error) {
	data, kind, err := c.get(ctx, p.large)
	if err != nil {
		return "", nil, nil, err
	}
	if ending = pictureEnd[kind]; ending == "" {
		return "", nil, nil, errNoPicture
	}
	copyright = map[string]any{"title": html.EscapeString(p.Title), "author": html.EscapeString(p.Author), "source": p.Page, "license": p.code}
	if p.version != "" {
		copyright["version"] = p.version
	}
	return ending, data, copyright, nil
}

// searchPictures is only called when the user searches.
func (s *Server) searchPictures(w http.ResponseWriter, r *http.Request) {
	var body struct{ Words string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	words := strings.TrimSpace(body.Words)
	if words == "" {
		fail(w, http.StatusBadRequest, errNoPicture)
		return
	}
	list, err := s.commons.search(r.Context(), words, 12)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]any{"pictures": s.commons.previews(r.Context(), list)})
}

// usePicture puts a picture that was found into the exercise.
func (s *Server) usePicture(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	s.commons.mu.Lock()
	found, ok := s.commons.found[body.ID]
	s.commons.mu.Unlock()
	if !ok {
		fail(w, http.StatusNotFound, errNoPicture)
		return
	}
	ending, data, copyright, err := s.commons.load(r.Context(), found)
	var result map[string]any
	if err == nil {
		result, err = s.addMedia("image", ending, data)
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	result["copyright"] = copyright
	reply(w, result)
}

// wished is a picture that an assistant asked for with some words.
type wished struct {
	file map[string]any
	data []byte
}

// findWishes replaces {"search": "words"} in what an assistant wrote by a
// picture that fits. The files join the exercise only if everything is taken over.
func (c *commons) findWishes(ctx context.Context, value any, files map[string]wished, own map[string]string) (any, error) {
	switch v := value.(type) {
	case []any:
		for i := range v {
			var err error
			if v[i], err = c.findWishes(ctx, v[i], files, own); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		words, ok := v["search"].(string)
		if !ok {
			for key := range v {
				var err error
				if v[key], err = c.findWishes(ctx, v[key], files, own); err != nil {
					return nil, err
				}
			}
			return v, nil
		}
		known, ok := files[words]
		if !ok {
			if len(files) >= 12 {
				return nil, errors.New("use at most 12 pictures")
			}
			if name, ok := strings.CutPrefix(words, "file:"); ok {
				name = strings.TrimSpace(name)
				kind := "image"
				if slices.Contains(uploadTypes["video"], strings.ToLower(filepath.Ext(name))) {
					kind = "video"
				}
				ending, data, err := readPicked(kind, func() (string, error) { return own[name], nil })
				if err == nil && data != nil {
					known.file, err = describeMedia(kind, ending, data)
				}
				if known.file == nil {
					return nil, fmt.Errorf("there is no file %q, take another one", name)
				}
				known.file["copyright"], known.data = map[string]any{"license": "U"}, data
				files[words] = known
				return known.file, nil
			}
			list, err := c.search(ctx, words, 3)
			if err != nil {
				return nil, fmt.Errorf("%w, leave the pictures out", err)
			}
			for _, p := range list {
				ending, data, copyright, err := c.load(ctx, p)
				if err != nil {
					continue
				}
				if known.file, err = describeMedia("image", ending, data); err == nil {
					known.file["copyright"], known.data = copyright, data
					break
				}
			}
			if known.file == nil && len(list) > 0 {
				return nil, errors.New("pictures cannot be loaded, leave them out")
			}
			if known.file == nil {
				return nil, fmt.Errorf("no picture was found for %q, use fewer or other words or leave it out", words)
			}
			files[words] = known
		}
		return known.file, nil
	}
	return value, nil
}
