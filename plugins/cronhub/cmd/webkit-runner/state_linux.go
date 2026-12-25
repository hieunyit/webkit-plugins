package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	credentialFile = "credentials.json"
	// attemptFile is the single-attempt record of releases before 0.6. A new runner moves it into attemptsDir at start.
	attemptFile = "attempt.json"
	// attemptsDir holds one record per attempt, attempts/<attempt_id>.json (docs/architecture/managed-scripts.md 2.2).
	attemptsDir   = "attempts"
	maxStateBytes = 400 << 10
	// drainFile asks the runner to drain: create it (webkit-runner drain does) and the runner stops claiming work.
	drainFile = "drain"

	// Audit copies of results the server permanently refused are kept in a
	// subdirectory, bounded by count and age.
	rejectedDir       = "rejected"
	maxRejectedCopies = 50
	maxRejectedAge    = 30 * 24 * time.Hour
)

type stateStore struct {
	dir  string
	lock *os.File
}

type attemptRecord struct {
	Offer        assignment `json:"offer"`
	StartEventID string     `json:"start_event_id"`
	// Renewed: the lease of this attempt was renewed at least once, so the server's lease can be later than
	// Offer.ExpiresAt.
	Renewed bool          `json:"renewed,omitempty"`
	Result  *resultReport `json:"result,omitempty"`
}

func openStateStore(dir string) (*stateStore, error) { return openStateStoreAs(dir, 0) }

// openStateStoreAs opens the state directory owned by owner: root (0) is the rule of Phase 1/2, the runner uid the one
// of Phase 3 (runner-privilege.md 2.3). For the runner user it first refuses any file in the directory that it does
// not own, before it creates or locks anything.
func openStateStoreAs(dir string, owner uint32) (*stateStore, error) {
	if owner == 0 {
		if err := trustedDirectories(dir); err != nil {
			return nil, fmt.Errorf("check runner state directory: %w", err)
		}
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0700 {
			return nil, errors.New("runner state directory must be root-owned with mode 0700")
		}
	} else {
		if err := trustedStateDir(dir, owner); err != nil {
			return nil, fmt.Errorf("check runner state directory: %w (%s)", err, migrateStateHint)
		}
		if err := refuseForeignStateFiles(dir, owner); err != nil {
			return nil, fmt.Errorf("check runner state directory: %w", err)
		}
	}
	lock, err := os.OpenFile(filepath.Join(dir, "runner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("lock runner state directory: %w", err)
	}
	s := &stateStore{dir, lock}
	// Temporary files of an interrupted write are removed here, once, under the state lock and before any writer of
	// this process exists. Nothing removes them later (not readAttempts, not pruneRejected): a concurrent writeAttempt owns its temporary file until the
	// rename, and deleting it from a reader failed the write ("rename .runner-write-...: no such file").
	for _, d := range []string{dir, filepath.Join(dir, attemptsDir), filepath.Join(dir, rejectedDir), filepath.Join(dir, localDir),
		filepath.Join(dir, localDir, rejectedDir)} {
		if err := clearWriteTemps(d); err != nil {
			_ = lock.Close()
			return nil, err
		}
	}
	return s, nil
}

// clearWriteTemps removes the temporary files an interrupted write left in dir. Only openStateStore calls it.
func clearWriteTemps(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".runner-write-") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("clear interrupted state write: %w", err)
		}
	}
	return nil
}

// readAttempts returns the durable attempt records, oldest file name first. It first moves a legacy attempt.json
// into attempts/ (idempotent, so a test or an operator that placed one is handled at any time, not only at start).
func (s *stateStore) readAttempts(identity binding, active ...map[string]bool) ([]*attemptRecord, error) {
	var busy map[string]bool
	if len(active) > 0 {
		busy = active[0]
	}
	if err := s.migrateLegacyAttempt(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, attemptsDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []*attemptRecord
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".runner-write-") {
			continue // a writer's temporary file, possibly in flight: never removed here (see openStateStore)
		}
		path := filepath.Join(s.dir, attemptsDir, name)
		if id, ok := strings.CutSuffix(name, ".json"); ok && busy[id] {
			// A worker of this process owns the attempt: its file is never set aside, whatever it looks like
			// (the worker rewrites it, and a second worker for the same attempt would run the task twice).
			if record, err := s.readAttemptFile(path, identity); err == nil {
				records = append(records, record)
			} else {
				records = append(records, &attemptRecord{Offer: assignment{attemptRef: attemptRef{AttemptID: id}}})
			}
			continue
		}
		record, err := s.readAttemptFile(path, identity)
		if err == nil && name != record.Offer.AttemptID+".json" {
			err = errors.New("the file name does not match its attempt")
		}
		if err != nil {
			// One bad record must not stop the runner (and every task in flight with it): it is set aside as an
			// audit copy and the runner goes on. The server learns of the attempt when its lease runs out.
			log.Printf("attempt record %s is unusable (%v); moving it to %s/", name, err, rejectedDir)
			if qerr := s.quarantine(path, name); qerr != nil {
				return nil, fmt.Errorf("set aside attempt record %s: %w", name, qerr)
			}
			continue
		}
		records = append(records, record)
	}
	return records, nil
}

// quarantine moves an unusable file into rejected/ under a name that cannot clash with the audit copies of results.
func (s *stateStore) quarantine(path, name string) error {
	dir := filepath.Join(s.dir, rejectedDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	target := filepath.Join(dir, time.Now().UTC().Format("20060102T150405.000000000Z")+"-corrupt-"+name)
	if err := os.Rename(path, target); err != nil {
		return err
	}
	s.pruneRejected(dir, time.Now())
	return syncDir(filepath.Join(s.dir, attemptsDir))
}

func (s *stateStore) readAttemptFile(path string, identity binding) (*attemptRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var record attemptRecord
	data, err := readBounded(file, maxStateBytes)
	if err != nil || decodeJSON(bytes.NewReader(data), &record) != nil {
		return nil, errors.New("cannot decode durable attempt record")
	}
	if !validUUID(record.StartEventID) || record.Offer.validate(identity) != nil {
		return nil, errors.New("durable attempt record does not match this runner")
	}
	if result := record.Result; result != nil && (result.attemptRef != record.Offer.attemptRef ||
		!validUUID(result.EventID) || len(result.Log) > maxLogBytes) {
		return nil, errors.New("invalid durable attempt result")
	}
	return &record, nil
}

// migrateLegacyAttempt moves the attempt.json of an earlier release into attempts/<attempt_id>.json with the same
// content, by an atomic rename. An older runner knows nothing of attempts/ and cannot refuse it, so a runner that
// finds both a legacy record and a non-empty attempts/ refuses to start: the two states would disagree about which
// attempt is in flight (downgrade is supported only from a drained state, see the README).
func (s *stateStore) migrateLegacyAttempt() error {
	legacy := filepath.Join(s.dir, attemptFile)
	if _, err := os.Lstat(legacy); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if entries, err := os.ReadDir(filepath.Join(s.dir, attemptsDir)); err == nil && countRecords(entries) > 0 {
		return fmt.Errorf("both %s and a non-empty %s/ exist in the state directory: a runner of an earlier release ran after this one; drain the runner, then keep only the records you want", attemptFile, attemptsDir)
	}
	file, err := os.Open(legacy)
	if err != nil {
		return err
	}
	var probe struct {
		Offer struct {
			AttemptID string `json:"attempt_id"`
		} `json:"offer"`
	}
	data, err := readBounded(file, maxStateBytes)
	file.Close()
	if err != nil || json.Unmarshal(data, &probe) != nil || !validUUID(probe.Offer.AttemptID) {
		return errors.New("cannot decode the legacy attempt record")
	}
	if err := os.MkdirAll(filepath.Join(s.dir, attemptsDir), 0700); err != nil {
		return err
	}
	if err := os.Rename(legacy, filepath.Join(s.dir, attemptsDir, probe.Offer.AttemptID+".json")); err != nil {
		return err
	}
	if err := syncDir(filepath.Join(s.dir, attemptsDir)); err != nil {
		return err
	}
	return s.sync()
}

// countRecords counts attempt records, not the temporary files of an interrupted write.
func countRecords(entries []os.DirEntry) int {
	n := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".runner-write-") {
			n++
		}
	}
	return n
}

// writeAttempt persists one attempt record durably.
func (s *stateStore) writeAttempt(record *attemptRecord) error {
	dir := filepath.Join(s.dir, attemptsDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return s.writeIn(dir, record.Offer.AttemptID+".json", record)
}

func (s *stateStore) write(name string, value any) error {
	return s.writeIn(s.dir, name, value)
}

func (s *stateStore) writeIn(dir, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxStateBytes {
		return errors.New("runner state exceeds the allowed size")
	}
	tmp, err := os.CreateTemp(dir, ".runner-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	return syncDir(dir)
}

func (s *stateStore) clearAttempt(id string) error {
	dir := filepath.Join(s.dir, attemptsDir)
	if err := os.Remove(filepath.Join(dir, id+".json")); err != nil {
		return err
	}
	return syncDir(dir)
}

// removeEmptyAttemptsDir leaves no attempts/ behind after a clean drain, so the state looks like the one of an
// earlier release and a downgrade is safe. It does nothing while any record is left.
func (s *stateStore) removeEmptyAttemptsDir() error {
	err := os.Remove(filepath.Join(s.dir, attemptsDir))
	if err == nil {
		return s.sync()
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTEMPTY) {
		return nil
	}
	return err
}

func (s *stateStore) sync() error { return syncDir(s.dir) }

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// rejectedAttempt is the audit copy of a result the server permanently refused.
type rejectedAttempt struct {
	RejectedAt time.Time     `json:"rejected_at"`
	HTTPStatus int           `json:"http_status"`
	Record     attemptRecord `json:"record"`
}

// reject keeps an audit copy of a permanently refused attempt, prunes old
// copies, and only then removes the active spool entry so a crash in between
// replays the report instead of losing it.
func (s *stateStore) reject(record attemptRecord, status int, now time.Time) error {
	dir := filepath.Join(s.dir, rejectedDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	name := now.UTC().Format("20060102T150405.000000000Z") + "-" + record.Offer.AttemptID + ".json"
	if err := s.writeIn(dir, name, rejectedAttempt{RejectedAt: now.UTC(), HTTPStatus: status, Record: record}); err != nil {
		return err
	}
	if err := s.sync(); err != nil {
		return err
	}
	s.pruneRejected(dir, now)
	return s.clearAttempt(record.Offer.AttemptID)
}

// pruneRejected is best effort: a failed prune never blocks claiming work.
func (s *stateStore) pruneRejected(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var copies []string
	for _, entry := range entries {
		switch name := entry.Name(); {
		case strings.HasPrefix(name, ".runner-write-"):
			// A writer's temporary file, possibly in flight (reject, localScheduler.reject): cleared only at start.
		case strings.HasSuffix(name, ".json"):
			copies = append(copies, name)
		}
	}
	sort.Strings(copies) // names start with a sortable UTC timestamp
	cutoff := now.Add(-maxRejectedAge).UTC().Format("20060102T150405.000000000Z")
	for i, name := range copies {
		if len(copies)-i > maxRejectedCopies || name < cutoff {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}
