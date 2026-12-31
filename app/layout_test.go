package app

// The layout of the page, measured in the headless Chromium of richtext_test.go.

import "testing"

// The list of exercise languages is as wide as its longest entry. It must give
// way, or the page scrolls sideways and the phone button is cut off.
func TestPreviewBarFitsNarrowWindow(t *testing.T) {
	p := openExercise(t, "H5P.SortParagraphs", nil)
	p.send("Emulation.setDeviceMetricsOverride", map[string]any{"width": 900, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	for language, preview := range map[string]string{"it": "Anteprima", "de": "Vorschau"} {
		p.eval(`call('/api/language', { language: ` + quoted(language) + ` }).then(() => 1)`)
		// Navigate returns when the old page is gone.
		p.send("Page.navigate", map[string]any{"url": p.eval(`location.href`)})
		p.wait(`document.querySelector('#previewtitle')?.textContent === ` + quoted(preview) + ` && !document.querySelector('#language').hidden`)
		if wider := p.eval(`document.documentElement.scrollWidth - document.documentElement.clientWidth`); wider != "0" {
			t.Errorf("%s: the page is %s px too wide", language, wider)
		}
		if p.eval(`document.querySelector('#phone').getBoundingClientRect().right <= document.documentElement.clientWidth`) != "true" {
			t.Errorf("%s: the phone button is cut off", language)
		}
	}
}
