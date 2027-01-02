//go:build !js

package app

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// German has a page of its own, all other languages get the English one.
func feedbackAddresses() map[string]string {
	all := map[string]string{}
	for _, language := range lang.All() {
		all[language.Code] = "https://opencourseauthor.com/en/#feedback"
	}
	all["de"] = "https://opencourseauthor.com/#mitreden"
	return all
}

func TestFeedbackOpensInTheBrowser(t *testing.T) {
	s, _ := opened(t)
	var addresses []string
	s.UseAI(ai.Keychain{}, func(address string) { addresses = append(addresses, address) })
	for code, want := range feedbackAddresses() {
		addresses = nil
		request(s, "GET", "/api/texts?system="+code, "")
		if w := request(s, "POST", "/api/ai/browse", `{"page":"feedback"}`); w.Code != 200 || len(addresses) != 1 || addresses[0] != want {
			t.Errorf("%s: %d, opened %q, want %q", code, w.Code, addresses, want)
		}
	}
	// The page cannot name an address, nor anything that is not in the list.
	addresses = nil
	for _, body := range []string{`{"page":"other"}`, `{"page":"https://example.com/"}`, `{"page":""}`, `{}`, `no JSON`} {
		if w := request(s, "POST", "/api/ai/browse", body); w.Code != 404 || addresses != nil {
			t.Errorf("%s: %d, opened %q", body, w.Code, addresses)
		}
	}
}

// The editor in a browser has a link of its own, see testdata/footer.js.
func TestFeedbackLinkInTheBrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node.js")
	}
	var codes []string
	for code := range feedbackAddresses() {
		codes = append(codes, code)
	}
	out, err := exec.Command(node, append([]string{"testdata/footer.js", "../web/editor/web.js"}, codes...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	var links map[string]struct{ TextContent, Href, Target, Rel string }
	if err := json.Unmarshal(out, &links); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for code, want := range feedbackAddresses() {
		link := links[code]
		// A new tab, so that the exercise stays.
		if link.Href != want || link.TextContent != "label" || link.Target != "_blank" || !strings.Contains(link.Rel, "noopener") {
			t.Errorf("%s: %+v, want %q", code, link, want)
		}
	}
}
