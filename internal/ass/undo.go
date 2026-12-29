// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import "sync"

// History provides thread-safe transactional Undo/Redo over Document mutations.
// Any UI edit, built-in FX batch, Lua macro, or ASR import commits atomically via Commit().
type History struct {
	mu       sync.Mutex
	undo     []snapshot
	redo     []snapshot
	maxDepth int
}

type snapshot struct {
	label string
	doc   *Document
}

func NewHistory(maxDepth int) *History {
	if maxDepth <= 0 {
		maxDepth = 100
	}
	return &History{maxDepth: maxDepth}
}

// Commit applies fn to doc inside a single undoable transaction.
// If fn returns an error, doc is restored to its pre-transaction state.
func (h *History) Commit(doc *Document, label string, fn func(*Document) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	before := doc.Clone()
	if err := fn(doc); err != nil {
		*doc = *before
		return err
	}
	doc.BumpVersion()
	h.undo = append(h.undo, snapshot{label: label, doc: before})
	if len(h.undo) > h.maxDepth {
		evict := len(h.undo) - h.maxDepth
		clear(h.undo[:evict])
		copy(h.undo, h.undo[evict:])
		h.undo = h.undo[:h.maxDepth]
	}
	clear(h.redo)
	h.redo = h.redo[:0]
	return nil
}

func (h *History) Undo(doc *Document) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.undo) == 0 {
		return "", false
	}
	last := h.undo[len(h.undo)-1]
	h.undo[len(h.undo)-1] = snapshot{}
	h.undo = h.undo[:len(h.undo)-1]
	h.redo = append(h.redo, snapshot{label: last.label, doc: doc.Clone()})
	revision := doc.Version
	*doc = *last.doc
	doc.Version = revision
	doc.BumpVersion()
	return last.label, true
}

func (h *History) Redo(doc *Document) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.redo) == 0 {
		return "", false
	}
	last := h.redo[len(h.redo)-1]
	h.redo[len(h.redo)-1] = snapshot{}
	h.redo = h.redo[:len(h.redo)-1]
	h.undo = append(h.undo, snapshot{label: last.label, doc: doc.Clone()})
	revision := doc.Version
	*doc = *last.doc
	doc.Version = revision
	doc.BumpVersion()
	return last.label, true
}

func (h *History) CanUndo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.undo) > 0
}

func (h *History) CanRedo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.redo) > 0
}
