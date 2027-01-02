package h5p

import (
	"bytes"
	"maps"
)

// Revision holds immutable JSON. Edits replace entire byte slices, so unchanged
// documents, libraries and media need no copies. Media names are never reused.
type Revision struct {
	manifest, content []byte
	info              Manifest
}

func (p *Package) Revision() Revision {
	return Revision{p.docs[manifestName], p.docs[contentName], p.Manifest}
}

func (r Revision) Equal(other Revision) bool {
	return bytes.Equal(r.manifest, other.manifest) && bytes.Equal(r.content, other.content)
}

func (r Revision) size() int { return len(r.manifest) + len(r.content) }

type revisions []Revision

const (
	maxSteps        = 50
	maxHistoryBytes = 32 << 20
)

func (list *revisions) push(r Revision) {
	*list = append(*list, r)
	remaining := maxHistoryBytes
	for i := len(*list) - 1; i >= 0; i-- {
		remaining -= (*list)[i].size()
		// Keep at least one step even for an unusually large document.
		if len(*list)-i > maxSteps || remaining < 0 && i < len(*list)-1 {
			clear((*list)[:i+1])
			*list = (*list)[i+1:]
			break
		}
	}
}

// History belongs to one open exercise, including across saves. The caller
// replaces it with an empty History when changing exercises.
type History struct {
	past, future revisions
	saved        Revision
}

func (h *History) CanUndo() bool { return len(h.past) > 0 }
func (h *History) CanRedo() bool { return len(h.future) > 0 }

// Record groups the edits of a single user action and ignores no-ops.
func (h *History) Record(p *Package, edit func() error) error {
	before := p.Revision()
	dirty := maps.Clone(p.dirty)
	if !p.Dirty() {
		h.saved = before
	}
	if err := edit(); err != nil {
		p.docs[manifestName], p.docs[contentName], p.Manifest = before.manifest, before.content, before.info
		p.dirty = dirty
		return err
	}
	if !p.Dirty() {
		h.saved = p.Revision()
	}
	if !before.Equal(p.Revision()) {
		h.past.push(before)
		h.future = nil
	}
	return nil
}

// Move changes the JSON, never the underlying archive. Comparing with the
// last successful save also works if a save happened between undo and redo.
func (h *History) Move(p *Package, redo bool) {
	from, to := &h.past, &h.future
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	i := len(*from) - 1
	next := (*from)[i]
	(*from)[i] = Revision{}
	*from = (*from)[:i]
	to.push(p.Revision())
	p.docs[manifestName], p.docs[contentName], p.Manifest = next.manifest, next.content, next.info
	p.dirty = map[string]bool{}
	if !bytes.Equal(h.saved.manifest, next.manifest) {
		p.dirty[manifestName] = true
	}
	if !bytes.Equal(h.saved.content, next.content) {
		p.dirty[contentName] = true
	}
}
