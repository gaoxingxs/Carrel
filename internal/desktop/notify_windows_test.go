//go:build windows

package desktop

import (
	"testing"
	"time"
)

func TestNotificationExpiryDoesNotRemoveReusedID(t *testing.T) {
	b := &balloons{shown: map[uint32]string{1: "same-notification"}, ids: map[string]uint32{"same-notification": 1}, expires: map[uint32]*time.Timer{}, generation: map[uint32]uint64{1: 2}}
	// Even the same logical notification can reuse this icon number.
	b.expire(1, 1)
	if b.shown[1] != "same-notification" {
		t.Fatal("old timer deleted replacement")
	}
	b.expire(1, 2)
	if len(b.shown) != 0 || len(b.ids) != 0 || len(b.generation) != 0 {
		t.Fatal("current expiry did not clean up")
	}
}
