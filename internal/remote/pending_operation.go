package remote

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// PendingOperation is written before sending a mutation. Reopening a client
// only queries this receipt; the stored operation must never be replayed.
type PendingOperation struct {
	HostID    string    `json:"hostId"`
	Epoch     string    `json:"serverEpoch"`
	Sequence  uint64    `json:"sequence"`
	Digest    string    `json:"digest"`
	Operation Operation `json:"operation"`
}

func (p PendingOperation) valid(id string) bool {
	return p.HostID == id && p.Epoch != "" && p.Sequence > 0 && p.Sequence < 1<<53 && p.Digest == p.Operation.Digest()
}

func (c *Connections) PendingOperation(id string) (*PendingOperation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.ContainsFunc(c.targets, func(t Target) bool { return t.ID == id }) {
		return nil, errors.New("device_not_saved")
	}
	data, err := readConnectionFile(filepath.Join(c.dir, id+".operation.json"), 128<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pending *PendingOperation
	if json.Unmarshal(data, &pending) != nil || pending != nil && !pending.valid(id) {
		return nil, errors.New("invalid_saved_operation")
	}
	return pending, nil
}

func (c *Connections) SavePendingOperation(id string, pending *PendingOperation) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.ContainsFunc(c.targets, func(t Target) bool { return t.ID == id }) || pending != nil && !pending.valid(id) {
		return errors.New("invalid_saved_operation")
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	if len(data) > 128<<10 {
		return errors.New("operation_too_large")
	}
	return writeFile(filepath.Join(c.dir, id+".operation.json"), data)
}
