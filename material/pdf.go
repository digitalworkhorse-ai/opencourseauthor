//go:build !js

package material

import (
	"fmt"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

const maxPages = 1500

// pdfReader is PDFium, the reader of Chrome. It runs as WebAssembly inside the
// program, so a broken document cannot do any harm. It starts with the first PDF.
type pdfReader struct {
	engine pdfium.Pdfium
}

func (r *pdfReader) pages(raw []byte) (pages []Page, err error) {
	defer func() {
		if e := recover(); e != nil {
			r.engine, err = nil, fmt.Errorf("this PDF cannot be read: %v", e)
		}
	}()
	if r.engine == nil {
		pool, err := webassembly.Init(webassembly.Config{MinIdle: 1, MaxIdle: 1, MaxTotal: 1})
		if err != nil {
			return nil, err
		}
		if r.engine, err = pool.GetInstance(30 * time.Second); err != nil {
			return nil, err
		}
	}
	doc, err := r.engine.OpenDocument(&requests.OpenDocument{File: &raw})
	if err != nil {
		return nil, err
	}
	defer r.engine.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	count, err := r.engine.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, err
	}
	for i := range min(count.PageCount, maxPages) {
		page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: i}}
		if text, err := r.engine.GetPageText(&requests.GetPageText{Page: page}); err == nil {
			pages = append(pages, Page{i + 1, text.Text})
		}
	}
	return pages, nil
}
