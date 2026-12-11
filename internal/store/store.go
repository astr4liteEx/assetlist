// Package store loads and saves one inventory file. It is the only code
// that writes the file: an inventory is client data, so a write replaces it
// atomically and leaves a file that changed underneath the command alone.
package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/assetlist/internal/model"
)

const (
	// MaxFile bounds the file, which is held in memory whole.
	MaxFile = 256 << 20
	// MaxLine is the most one record may occupy. It matches the shared JSON
	// Lines reader, so a file this package writes can be loaded again.
	MaxLine = record.MaxLine
)

const (
	// LockWait bounds the wait for another command's write.
	LockWait = 10 * time.Second
	// MissingRev is the revision of a file that does not exist.
	MissingRev = "missing"
)

// lockWait is LockWait; tests shorten it to exercise contention.
var lockWait = LockWait

// saveHook runs after the replacement is written and synced but before the
// target is read again. Tests use it to hold the final window open; it is nil
// in a normal run.
var saveHook func()

// ErrChanged stops a write that would undo somebody else's.
var ErrChanged = errors.New("the inventory changed since it was read; run the command again")

// Problem is one line of the file that cannot be used.
type Problem struct {
	Path    string
	Line    int
	Rule    string
	Message string
}

// entry is one line of the file.
type entry struct {
	// raw is the line as it is in the file, and nil once the record has
	// changed: a write keeps every other line byte for byte.
	raw []byte
	rec *model.Record
}

// Store is an inventory held in memory.
type Store struct {
	Path    string
	Exists  bool
	Rev     string
	entries []*entry
	byID    map[string]*entry
	ids     model.IDs
}

// Load reads and checks a whole inventory. A file with anything wrong is not
// used at all: working from part of it, a write could lose the rest.
func Load(path string) (*Store, []Problem, error) {
	s := &Store{Path: path, Rev: MissingRev, byID: map[string]*entry{}, ids: model.IDs{}}
	data, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	s.Exists, s.Rev = true, hash(data)
	var problems []Problem
	lines := map[*model.Record]int{}
	for rec, err := range record.Records(bytes.NewReader(data)) {
		if err != nil {
			var lineErr *record.LineError
			if errors.As(err, &lineErr) {
				problems = append(problems, Problem{Path: path, Line: lineErr.Line, Rule: "input", Message: lineErr.Err.Error()})
				continue
			}
			return nil, nil, err
		}
		e := &entry{raw: append([]byte(nil), rec.Raw...)}
		if strings.HasPrefix(rec.Kind, "inventory-") {
			r, err := model.Decode(rec.Raw)
			if err == nil && s.byID[r.ID] != nil {
				err = fmt.Errorf("%s is already the ID of another record", r.ID)
			}
			if err != nil {
				problems = append(problems, Problem{Path: path, Line: rec.Line, Rule: "readable", Message: err.Error()})
				continue
			}
			e.rec = r
			lines[r] = rec.Line
		}
		s.add(e)
	}
	if len(problems) == 0 {
		for _, rec := range s.Records() {
			if err := s.checkReferences(rec); err != nil {
				problems = append(problems, Problem{Path: path, Line: lines[rec], Rule: "readable", Message: err.Error()})
			}
		}
	}
	if len(problems) > 0 {
		return nil, problems, nil
	}
	return s, nil, nil
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err == nil && len(data) > MaxFile {
		err = errors.New("is larger than 256 MiB")
	}
	return data, err
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func (s *Store) add(e *entry) {
	s.entries = append(s.entries, e)
	if e.rec == nil {
		return
	}
	s.byID[e.rec.ID] = e
	s.ids.Use(e.rec.ID)
}

// Records are the inventory's own records in file order.
func (s *Store) Records() []*model.Record {
	var out []*model.Record
	for _, e := range s.entries {
		if e.rec != nil {
			out = append(out, e.rec)
		}
	}
	return out
}

// Get finds a record of one kind by ID.
func (s *Store) Get(kind, id string) *model.Record {
	if e := s.byID[id]; e != nil && e.rec.Kind == kind {
		return e.rec
	}
	return nil
}

// Find finds any record by ID.
func (s *Store) Find(id string) *model.Record {
	if e := s.byID[id]; e != nil {
		return e.rec
	}
	return nil
}

// IDs exposes the ID allocator for a command that creates several records.
func (s *Store) IDs() model.IDs { return s.ids }

// Add appends a new record. Observations are append-only: a caller can add
// one but never replace or remove it.
func (s *Store) Add(rec *model.Record) error {
	saved := rec.Clone()
	if saved.ID == "" {
		saved.ID = s.ids.Next(saved.Kind)
	}
	if err := saved.Validate(); err != nil {
		return err
	}
	if s.byID[saved.ID] != nil {
		return fmt.Errorf("%s already exists", saved.ID)
	}
	if err := s.checkReferences(saved); err != nil {
		return err
	}
	s.add(&entry{rec: saved})
	*rec = *saved.Clone()
	return nil
}

// Remove deletes a record of one kind that nothing else needs. Historical
// members, such as a verification's frozen identity, are decisions and not
// references: they may still name the removed ID. The ID is not reused.
func (s *Store) Remove(kind, id string) error {
	e := s.byID[id]
	if e == nil || e.rec.Kind != kind {
		return fmt.Errorf("%s is not a %s here", id, kind)
	}
	for _, r := range s.Records() {
		if r.ID != id && refersTo(r, id) {
			return fmt.Errorf("%s is used by %s", id, r.ID)
		}
	}
	for i, candidate := range s.entries {
		if candidate == e {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			break
		}
	}
	delete(s.byID, id)
	return nil
}

// refersTo reports whether a record's current members name id. A frozen
// verification identity or an assessed identity is history, not a reference.
func refersTo(r *model.Record, id string) bool {
	if r.AssetID == id || r.ServiceID == id || r.ComponentID == id || r.SubjectID == id {
		return true
	}
	return r.Source != nil && r.Source.ScanID == id
}

// Retarget moves an observation's asset and service references. What the
// source saw, including its identity, claim, date, source and component,
// stays untouched. Asset merge and split use this; import never does.
func (s *Store) Retarget(rec *model.Record) error {
	old := s.byID[rec.ID]
	if old == nil || old.rec.Kind != model.KindObservation || rec.Kind != model.KindObservation {
		return fmt.Errorf("%s is not an observation here", rec.ID)
	}
	if !sameApartFromPlace(old.rec, rec) {
		return fmt.Errorf("%s is an observation; only its asset and service can move", rec.ID)
	}
	clone := rec.Clone()
	if err := clone.Validate(); err != nil {
		return err
	}
	if err := s.checkReferences(clone); err != nil {
		return err
	}
	old.rec, old.raw = clone, nil
	return nil
}

// sameApartFromPlace compares every stored member of two observations except
// the asset and service they are attached to.
func sameApartFromPlace(a, b *model.Record) bool {
	left, right := a.Clone(), b.Clone()
	left.AssetID, left.ServiceID = "", ""
	right.AssetID, right.ServiceID = "", ""
	leftBytes, err := model.Encode(left)
	if err != nil {
		return false
	}
	rightBytes, err := model.Encode(right)
	if err != nil {
		return false
	}
	return bytes.Equal(leftBytes, rightBytes)
}

// Put replaces an existing record of the same kind. An observation cannot be
// changed; only its place may move through Retarget, and a new sighting is
// otherwise added.
func (s *Store) Put(rec *model.Record) error {
	old := s.byID[rec.ID]
	if old == nil {
		return fmt.Errorf("%s does not exist", rec.ID)
	}
	if old.rec.Kind != rec.Kind {
		return fmt.Errorf("%s is the ID of a %s", rec.ID, old.rec.Kind)
	}
	if old.rec.Kind == model.KindObservation {
		return fmt.Errorf("%s is an observation; sightings are append-only", rec.ID)
	}
	clone := rec.Clone()
	if err := clone.Validate(); err != nil {
		return err
	}
	if err := s.checkReferences(clone); err != nil {
		return err
	}
	old.rec, old.raw = clone, nil
	return nil
}

func (s *Store) checkReferences(rec *model.Record) error {
	if rec.Kind == model.KindAsset {
		return nil
	}
	if rec.Kind == model.KindScan {
		return nil
	}
	if rec.AssetID != "" && s.Get(model.KindAsset, rec.AssetID) == nil {
		return fmt.Errorf("%s belongs to %s, which is not an asset here", rec.ID, rec.AssetID)
	}
	if rec.ServiceID != "" && s.Get(model.KindService, rec.ServiceID) == nil {
		return fmt.Errorf("%s is about %s, which is not a service here", rec.ID, rec.ServiceID)
	}
	if rec.ComponentID != "" && s.Get(model.KindComponent, rec.ComponentID) == nil {
		return fmt.Errorf("%s is about %s, which is not a component here", rec.ID, rec.ComponentID)
	}
	if rec.Kind == model.KindAssessment && s.Get(model.KindComponent, rec.SubjectID) == nil {
		return fmt.Errorf("%s assesses %s, which is not a component here", rec.ID, rec.SubjectID)
	}
	if rec.Source != nil && rec.Source.ScanID != "" && s.Get(model.KindScan, rec.Source.ScanID) == nil {
		return fmt.Errorf("%s came from %s, which is not a scan here", rec.ID, rec.Source.ScanID)
	}
	return nil
}

// Bytes is the file's contents: unchanged lines byte for byte, changed ones
// encoded again. A record that would not fit the shared reader's line limit is
// refused here, before it can be written into a file that cannot be loaded.
func (s *Store) Bytes() ([]byte, error) {
	var b bytes.Buffer
	for _, e := range s.entries {
		line := e.raw
		if line == nil {
			var err error
			if line, err = model.Encode(e.rec); err != nil {
				return nil, err
			}
		}
		if len(line) > MaxLine {
			if e.rec != nil {
				return nil, fmt.Errorf("%s is %d bytes; a record may be at most %d", e.rec.ID, len(line), MaxLine)
			}
			return nil, fmt.Errorf("a record is %d bytes; a record may be at most %d", len(line), MaxLine)
		}
		b.Write(line)
		b.WriteByte('\n')
		if b.Len() > MaxFile {
			return nil, errors.New("the inventory would be larger than 256 MiB")
		}
	}
	return b.Bytes(), nil
}

// Save writes the inventory in one step: a reader sees the old file or the
// new one, never part of either, and a file somebody else changed since it
// was read is left alone. Writers hold the folder lock, so two commands are
// serialized. The target is read and hashed again immediately before the
// rename; an editor that writes the file in place without taking that lock can
// still change it between that check and the rename, so the guarantee covers
// commands, not unlocked in-place editors.
func (s *Store) Save() error {
	data, err := s.Bytes()
	if err != nil {
		return err
	}
	if s.Exists && hash(data) == s.Rev {
		return nil
	}
	// The target of a link is replaced, not the link.
	path := s.Path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := lock(dir); err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	for _, step := range []func() error{func() error { return tmp.Chmod(mode) }, tmp.Sync, tmp.Close} {
		if stepErr := step(); err == nil {
			err = stepErr
		}
	}
	if err != nil {
		return err
	}
	if saveHook != nil {
		saveHook()
	}
	// An editor does not take the lock, so look again at the last moment.
	now := MissingRev
	if current, err := readFile(path); err == nil {
		now = hash(current)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if now != s.Rev {
		return ErrChanged
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	s.Exists, s.Rev = true, hash(data)
	return dir.Sync()
}

// lock takes the folder's lock, which ends with the process and leaves no
// file behind.
func lock(dir *os.File) error {
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("another command has been writing here for too long; run the command again")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
