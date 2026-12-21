package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/hieunyit/plugins/cronhub/backend/internal/logstore"
	"github.com/hieunyit/webkit/go/module"
)

var errStorageFenceUnavailable = errors.New("cronhub: durable storage sealing is unavailable")

// storageSealer is additive so CronHub can be compiled against the old Storage
// interface while requiring the host's new durable per-key fence at runtime.
type storageSealer interface {
	SealAndDelete(context.Context, string) error
}

type storageObjects struct {
	store  module.Storage
	sealer storageSealer
}

func newStorageObjects(store module.Storage) (*storageObjects, error) {
	if store == nil {
		return nil, module.ErrStorageUnavailable
	}
	sealer, ok := store.(storageSealer)
	if !ok {
		return nil, errStorageFenceUnavailable
	}
	return &storageObjects{store: store, sealer: sealer}, nil
}

func (o *storageObjects) Put(ctx context.Context, key string, data []byte, expected logstore.ObjectInfo) error {
	if o == nil || o.store == nil || expected.Size != int64(len(data)) || expected.SHA256 != sha256.Sum256(data) {
		return logstore.ErrIntegrity
	}
	got, err := o.store.Put(ctx, key, bytes.NewReader(data), module.PutOptions{
		ContentType: "application/gzip", MaxSize: expected.Size,
	})
	if err != nil {
		return err
	}
	if got.Size != expected.Size || got.SHA256 != hex.EncodeToString(expected.SHA256[:]) {
		return fmt.Errorf("%w: storage put metadata differs from archive", logstore.ErrIntegrity)
	}
	return nil
}

func (o *storageObjects) Stat(ctx context.Context, key string) (logstore.ObjectInfo, error) {
	if o == nil || o.store == nil {
		return logstore.ObjectInfo{}, module.ErrStorageUnavailable
	}
	got, err := o.store.Stat(ctx, key)
	if err != nil {
		if errors.Is(err, module.ErrNotFound) {
			return logstore.ObjectInfo{}, logstore.ErrNotFound
		}
		return logstore.ObjectInfo{}, err
	}
	decoded, err := hex.DecodeString(got.SHA256)
	if err != nil || len(decoded) != sha256.Size {
		return logstore.ObjectInfo{}, logstore.ErrIntegrity
	}
	var sum [sha256.Size]byte
	copy(sum[:], decoded)
	return logstore.ObjectInfo{Size: got.Size, SHA256: sum}, nil
}

func (o *storageObjects) Get(ctx context.Context, key string, maxBytes int64) ([]byte, error) {
	if o == nil || o.store == nil || maxBytes < 1 {
		return nil, module.ErrStorageUnavailable
	}
	reader, info, err := o.store.Get(ctx, key)
	if err != nil {
		if errors.Is(err, module.ErrNotFound) {
			return nil, logstore.ErrNotFound
		}
		return nil, err
	}
	defer reader.Close()
	if info.Size < 0 || info.Size > maxBytes {
		return nil, logstore.ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) > maxBytes || int64(len(data)) != info.Size || hex.EncodeToString(sum[:]) != info.SHA256 {
		return nil, logstore.ErrIntegrity
	}
	return data, nil
}

func (o *storageObjects) SealAndDelete(ctx context.Context, key string) error {
	if o == nil || o.sealer == nil {
		return errStorageFenceUnavailable
	}
	return o.sealer.SealAndDelete(ctx, key)
}
