package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/batchslip-rmc-dispatch-mix-design-log/internal/batch"
)

// Store keeps the book in memory and on disk in one plain JSON file. Writes go
// to a temporary file in the same directory and are then renamed over the old
// one, so a crash or a full disk leaves the previous good file intact. Memory
// changes only after the file is saved.
type Store struct {
	mu   sync.RWMutex
	path string
	book *batch.Book
}

// OpenStore loads the data file, or starts an empty book if there is none.
// An empty, cut-off or foreign file is refused with what to do about it; it
// is never opened as an empty book.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, book: batch.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or move the file away to start a new book", absolute)
	}
	loaded := &batch.Book{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is damaged or cut off (%v): put your backup copy in its place", absolute, err)
	}
	if err := loaded.Check(); err != nil {
		return nil, fmt.Errorf("the data file %s cannot be read as a BatchSlip book: %v; put your backup copy in its place", absolute, err)
	}
	s.book = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the book under a read lock. fn must not keep it.
func (s *Store) Read(fn func(b *batch.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Verify re-walks the hash chain.
func (s *Store) Verify() batch.Verification {
	var v batch.Verification
	s.Read(func(b *batch.Book) { v = batch.Verify(b.Entries) })
	return v
}

// Write runs fn against a copy of the book, saves the copy, and only then
// makes it the book. If fn or the save fails, memory and disk both still hold
// what they held before.
func (s *Store) Write(fn func(b *batch.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.book)
	if err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	next := &batch.Book{}
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the book: %w", err)
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.book = next
	return nil
}

func (s *Store) save(b *batch.Book) error {
	raw, err := json.MarshalIndent(b, "", " ")
	if err != nil {
		return fmt.Errorf("could not encode the book: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// The book holds customers, sites and vehicle numbers: readable by its owner only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
