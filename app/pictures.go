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
	"log"
	"mime"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// Pictures come from Wikimedia Commons, because everything there may be used
// freely and the author and license can be read by a program.
const (
	commonsAPI  = "https://commons.wikimedia.org/w/api.php"
	commonsName = "OpenCourseAuthor (https://opencourseauthor.com)"

	previewWidth = 330 // Wikimedia makes only certain sizes
	pictureWidth = 1280
	maxPicture   = 20 << 20

	patience = 10 * time.Second // for one picture: searching and loading
)

// commons finds pictures and remembers what it found, so that the page can
// name a picture but never an address.
type commons struct {
	api, name string
	client    http.Client
	patience  time.Duration
	mu        sync.Mutex
	found     map[string]picture
}

func newCommons() *commons {
	return &commons{api: commonsAPI, name: commonsName, client: http.Client{Timeout: 25 * time.Second}, patience: patience, found: map[string]picture{}}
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

var (
	errNoPicture = errors.New("no picture was found")
	errBusy      = errors.New("Wikimedia Commons is busy")
	errOffline   = errors.New("Wikimedia Commons cannot be reached")
)

// get asks again after a moment if there were too many requests.
func (c *commons) get(ctx context.Context, address string) ([]byte, string, error) {
	for try := 1; ; try++ {
		data, kind, wait, err := c.request(ctx, address)
		if wait == 0 || try == 4 {
			return data, kind, err
		}
		if err := pause(ctx, wait); err != nil {
			return nil, "", err
		}
	}
}

// pause waits, but not longer than somebody waits for us.
func pause(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return gaveUp(ctx)
	case <-time.After(wait):
		return nil
	}
}

// gaveUp tells why the time of a request is over.
func gaveUp(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errBusy
	}
	return ctx.Err()
}

// request returns errBusy if Wikimedia is overloaded and errOffline only if
// there is no connection to it. wait is set if it asks to come back.
func (c *commons) request(ctx context.Context, address string) (data []byte, kind string, wait time.Duration, err error) {
	if ctx.Err() != nil {
		return nil, "", 0, gaveUp(ctx)
	}
	var connected atomic.Bool
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				connected.Store(true)
			}
		},
	})
	req, err := http.NewRequestWithContext(traced, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", 0, err
	}
	if runtime.GOOS != "js" { // browsers do not allow it
		req.Header.Set("User-Agent", c.name)
	}
	resp, err := c.client.Do(req)
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return nil, "", 0, ctx.Err()
	case err != nil && unreachable(err, connected.Load()):
		return nil, "", 0, errOffline
	case err != nil:
		return nil, "", 0, errBusy
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		wait = time.Duration(min(max(seconds, 1), 5)) * time.Second
		return nil, "", wait, errBusy
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return nil, "", 0, errBusy
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxPicture+1))
	if err != nil { // it broke off or took too long
		return nil, "", 0, errBusy
	}
	if resp.StatusCode != http.StatusOK || len(data) > maxPicture {
		return nil, "", 0, fmt.Errorf("Wikimedia Commons answers with %d", resp.StatusCode)
	}
	if bytes.HasPrefix(data, []byte(`{"error"`)) { // also comes with status 200
		return nil, "", 0, errBusy
	}
	kind, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, kind, 0, nil
}

var (
	tags       = regexp.MustCompile(`<[^>]*>`)
	operator   = regexp.MustCompile(`^(\p{L}+:)+`) // such as intitle:
	ccLicense  = regexp.MustCompile(`^cc-(by|by-sa)-(\d\.\d)(-|$)`)
	pictureEnd = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif"}
)

// licenseCode returns nothing for licenses that H5P cannot store. The copyright
// of a picture has public domain as one license with versions.
func licenseCode(name string) (code, version string) {
	name = strings.ToLower(name)
	switch cc := ccLicense.FindStringSubmatch(name); {
	case cc != nil:
		return "CC " + strings.ToUpper(cc[1]), cc[2]
	case name == "cc0" || strings.HasPrefix(name, "cc-zero"):
		return "PD", "CC0 1.0"
	case name == "pd" || strings.HasPrefix(name, "pd-"):
		return "PD", "CC PDM"
	}
	return "", ""
}

// search returns up to count pictures, the best one first, without previews. If
// the search is overloaded, it looks in the titles only, which often still works.
func (c *commons) search(ctx context.Context, words string, count int) ([]picture, error) {
	list, wait, err := c.query(ctx, words+" filetype:bitmap|drawing", count)
	if !errors.Is(err, errBusy) {
		return list, err
	}
	for _, query := range titleQueries(words) {
		if err := pause(ctx, wait); err != nil {
			return nil, err
		}
		list, wait, err = c.query(ctx, query, count)
		if err != nil && !errors.Is(err, errBusy) {
			return nil, err
		}
		if len(list) > 0 {
			return list, nil
		}
	}
	return nil, errBusy // titles alone cannot tell that there is no such picture
}

// titleQueries looks for the words as a phrase and then one by one. Quotes and
// search operators are left out, and so are words that should not appear.
func titleQueries(words string) []string {
	var plain []string
	for _, field := range strings.Fields(words) {
		if strings.HasPrefix(field, "-") || strings.HasPrefix(field, "!") || field == "AND" || field == "OR" || field == "NOT" {
			continue
		}
		field = operator.ReplaceAllString(field, "")
		plain = append(plain, strings.FieldsFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && r != '\'' && r != '’'
		})...)
	}
	if len(plain) == 0 {
		return nil
	}
	queries := []string{`intitle:"` + strings.Join(plain, " ") + `"`}
	if len(plain) > 1 {
		queries = append(queries, "intitle:"+strings.Join(plain, " intitle:"))
	}
	return queries
}

// query asks for one search. A slow one leaves time for the others.
func (c *commons) query(ctx context.Context, search string, count int) ([]picture, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, c.patience*2/5)
	defer cancel()
	query := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "origin": {"*"},
		"generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"20"}, "gsrsearch": {search},
		"prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata"}, "iiurlwidth": {fmt.Sprint(previewWidth)},
		"iiextmetadatafilter": {"Artist|License|LicenseShortName|ObjectName"},
	}
	data, _, wait, err := c.request(ctx, c.api+"?"+query.Encode())
	if err != nil {
		return nil, wait, err
	}
	var answer struct{ Query struct{ Pages []commonsPage } }
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, 0, errBusy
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
	return list, 0, nil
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
	ctx, cancel := context.WithTimeout(r.Context(), s.commons.patience)
	defer cancel()
	list, err := s.commons.search(ctx, words, 12)
	if err != nil {
		failPictures(w, err)
		return
	}
	found := len(list)
	if list = s.commons.previews(r.Context(), list); len(list) == 0 && found > 0 {
		failPictures(w, errBusy) // the search has just answered, so it is not the connection
		return
	}
	reply(w, map[string]any{"pictures": list})
}

// failPictures gives the page the reason, a key of texts.page.pictures.
func failPictures(w http.ResponseWriter, err error) {
	reason := ""
	switch {
	case errors.Is(err, errBusy):
		reason = "busy"
	case errors.Is(err, errOffline):
		reason = "offline"
	}
	log.Print("pictures: ", err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	json.NewEncoder(w).Encode(map[string]any{"success": false, "message": err.Error(), "reason": reason})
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
	ctx, cancel := context.WithTimeout(r.Context(), s.commons.patience)
	defer cancel()
	ending, data, copyright, err := s.commons.load(ctx, found)
	var result map[string]any
	if err == nil {
		result, err = s.addMedia("image", ending, data)
	}
	if err != nil {
		failPictures(w, err)
		return
	}
	result["copyright"] = copyright
	reply(w, result)
}

// wished is a picture that an assistant asked for with some words. If there is
// none, why says so, and file only marks the place, see h5p.Missing.
type wished struct {
	file map[string]any
	data []byte
	why  error
}

const (
	mostPictures = 12
	mostWishes   = 2 * mostPictures // words that are searched for, also in vain
)

// picture finds and loads the first picture that fits the words.
func (c *commons) picture(ctx context.Context, words string) (wished, error) {
	ctx, cancel := context.WithTimeout(ctx, c.patience)
	defer cancel()
	list, err := c.search(ctx, words, 3)
	if err != nil {
		return wished{}, err
	}
	err = errNoPicture
	for _, p := range list {
		ending, data, copyright, failed := c.load(ctx, p)
		if failed == nil {
			var file map[string]any
			if file, failed = describeMedia("image", ending, data); failed == nil {
				file["copyright"] = copyright
				return wished{file: file, data: data}, nil
			}
		}
		err = fmt.Errorf("it cannot be loaded: %w", failed)
	}
	return wished{}, err
}

// findWishes replaces {"search": "words"} in what an assistant wrote by a
// picture that fits. The files join the exercise only if everything is taken
// over. A picture that cannot be had does not stop the others.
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
			pictures := 0
			for _, one := range files {
				if one.why == nil {
					pictures++
				}
			}
			if pictures >= mostPictures {
				return nil, fmt.Errorf("use at most %d pictures", mostPictures)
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
			} else {
				err := errNoPicture
				if len(files) < mostWishes {
					known, err = c.picture(ctx, words)
				}
				if errors.Is(ctx.Err(), context.Canceled) {
					return nil, ctx.Err()
				}
				if err != nil {
					known = wished{why: err, file: map[string]any{"path": fmt.Sprintf("%s%d", h5p.Missing, len(files)), "mime": "image/png", "width": 4, "height": 3}}
				}
			}
			files[words] = known
		}
		return known.file, nil
	}
	return value, nil
}
