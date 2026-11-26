package workspace

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTaskHistoryBoundedAndSnapshotSafe(t *testing.T) {
	task := Task{ID: "t"}
	now := time.Now()
	task.RecordStatus("working", "", now)
	snapshot := task
	for i := range 100 {
		status := "waiting"
		if i%2 == 0 {
			status = "working"
		}
		task.RecordStatus(status, "request", now.Add(time.Duration(i)*time.Second))
	}
	if len(task.History) != 64 || len(snapshot.History) != 1 || snapshot.History[0].Message != "" {
		t.Fatal("unbounded history or changed writer snapshot")
	}
	if task.RecordStatus(task.Status, task.StatusMessage, time.Now()) {
		t.Fatal("unchanged status was written")
	}
	b, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var restored Task
	if err := json.Unmarshal(b, &restored); err != nil || len(restored.History) != 64 || restored.Status != task.Status {
		t.Fatalf("round trip: %v %+v", err, restored)
	}
	var legacy Task
	if err := json.Unmarshal([]byte(`{"id":"old","title":"Legacy","done":true}`), &legacy); err != nil || !legacy.Done || legacy.Status != "" {
		t.Fatal("legacy task incompatible")
	}
}
