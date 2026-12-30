package material

import "errors"

// The browser edition has no folders.
type pdfReader struct{}

func (*pdfReader) pages([]byte) ([]Page, error) { return nil, errors.New("not in the browser") }
