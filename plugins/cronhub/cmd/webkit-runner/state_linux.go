package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	credentialFile = "credentials.json"
	attemptFile    = "attempt.json"
	maxStateBytes  = 400 << 10
)

type stateStore struct {
	dir  string
	lock *os.File
}

type attemptRecord struct {
	Offer        assignment    `json:"offer"`
	StartEventID string        `json:"start_event_id"`
	Result       *resultReport `json:"result,omitempty"`
}

func openStateStore(dir string) (*stateStore, error) {
	if err := trustedDirectories(dir); err != nil {
		return nil, fmt.Errorf("check runner state directory: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		return nil, errors.New("runner state directory must be root-owned with mode 0700")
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
	entries, err := os.ReadDir(dir)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".runner-write-") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			_ = lock.Close()
			return nil, fmt.Errorf("clear interrupted state write: %w", err)
		}
	}
	return s, nil
}

func (s *stateStore) readAttempt(identity binding) (*attemptRecord, error) {
	file, err := os.Open(filepath.Join(s.dir, attemptFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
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

func (s *stateStore) write(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxStateBytes {
		return errors.New("runner state exceeds the allowed size")
	}
	tmp, err := os.CreateTemp(s.dir, ".runner-write-*")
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
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, name)); err != nil {
		return err
	}
	return s.sync()
}

func (s *stateStore) clearAttempt() error {
	if err := os.Remove(filepath.Join(s.dir, attemptFile)); err != nil {
		return err
	}
	return s.sync()
}

func (s *stateStore) sync() error {
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
