package remote

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPendingOperationSurvivesReopenAndRejectsDamage(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenConnections(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := newDeviceKey(t).Public
	if _, err := c.PairingIdentity(key); err != nil {
		t.Fatal(err)
	}
	if err := c.Remember(Target{Name: "test", Endpoint: "https://example.com", PublicKey: key}, key); err != nil {
		t.Fatal(err)
	}
	id := HostIdentity(key)
	op := Operation{Action: "stop", SessionID: "session", RunID: "run"}
	p := &PendingOperation{HostID: id, Epoch: "epoch", Sequence: 1, Digest: op.Digest(), Operation: op}
	if err := c.SavePendingOperation(id, p); err != nil {
		t.Fatal(err)
	}
	c2, err := OpenConnections(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c2.PendingOperation(id)
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("pending: %+v %v", got, err)
	}
	p.Sequence = 0
	if err := c.SavePendingOperation(id, p); err == nil {
		t.Fatal("invalid sequence saved")
	}
	if got, _ := c.PendingOperation(id); got.Sequence != 1 {
		t.Fatal("invalid request overwrote pending")
	}
	if err := c.SavePendingOperation(id, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := c.PendingOperation(id); got != nil || err != nil {
		t.Fatal("review did not clear pending")
	}
	if err := os.WriteFile(filepath.Join(c.dir, id+".operation.json"), []byte(`{"hostId":"another-target"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PendingOperation(id); err == nil {
		t.Fatal("damaged receipt silently discarded")
	}
	if err := c.SavePendingOperation("../other", nil); err == nil {
		t.Fatal("invalid target path accepted")
	}
}
