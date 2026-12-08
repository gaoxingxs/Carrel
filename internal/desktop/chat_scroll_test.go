package desktop

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func appendChatRecord(t *testing.T, path, record string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(record + "\n")
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestChatHistoryOpensAtEndWithoutScrolling(t *testing.T) {
	ui.
		// Four full index batches, then a metadata-only batch. The last batch
		// must finish loading even though it contributes no message refs.
		TakeTurn(t)

	const turns = 1024
	a, id, _ := chatFixture(t, turns)
	path := a.state.Sessions[0].SourcePath
	appendChatRecord(t, path, `{"type":"metadata"}`)
	tt := newTester(t, a.view, 1200, 800)
	waitUI(t, tt, func() bool {
		v := a.chats[id]
		if v == nil {
			return false
		}
		if v.loading {
			if v.listShown || len(v.pending) != 0 || len(v.bodies) != 0 {
				t.Fatal("partial history was rendered or its bodies were requested")
			}
			return false
		}
		first, last := v.list.Visible()
		if len(v.users) != turns || last != len(v.rows)-1 || !v.list.AtEnd() {
			t.Fatalf("first visible frame missed the tail: users=%d rows=%d visible=%d..%d atEnd=%v", len(v.users), len(v.rows), first, last, v.list.AtEnd())
		}
		if last-first > 30 || len(v.pending) > 35 {
			t.Fatal("opening built more than the visible tail", first, last, len(v.pending))
		}
		return true
	})
	v := a.chats[id]
	// Check every hydration frame, without advancing animation time: the
	// short index previews expand into Markdown without a scroll replay.
	waitUI(t, tt, func() bool {
		if v.list.FollowAnimation != nil || !v.list.AtEnd() {
			t.Fatal("initial body hydration animated away from the end")
		}
		return len(v.bodies) > 0 && len(v.pending) == 0
	})
	for key := range v.bodies {
		if i, ok := v.ids[key]; !ok || i < len(v.refs)-40 {
			t.Fatal("opening read a body outside the tail", key)
		}
	}
	// A later live update still enables normal smooth following.
	appendChatRecord(t, path, `{"type":"assistant","uuid":"live-reply","message":{"content":"A new live reply"}}`)
	waitUI(t, tt, func() bool { _, ok := v.ids["live-reply:0"]; return ok })
	if v.list.FollowAnimation != &ui.Smooth {
		t.Fatal("live updates lost smooth following")
	}
	tt.Advance(time.Second)
	if !v.list.AtEnd() {
		t.Fatal("live update did not follow the end")
	}
}

func TestChatReactivationPreservesPositionWithoutAnimatingBacklog(t *testing.T) {
	ui.TakeTurn(t)
	for _, atEnd := range []bool{true, false} {
		t.Run(fmt.Sprint("atEnd=", atEnd), func(t *testing.T) {
			a, id, _ := chatFixture(t, 100)
			tt := newTester(t, a.view, 1200, 800)
			v := waitChat(t, a, id, tt, 100)
			if !atEnd {
				v.jumpUser(20)
				publishFrame(tt)
				waitUI(t, tt, func() bool { return len(v.pending) == 0 })
			}
			first, _ := v.list.Visible()
			v.list.FollowAnimation = &ui.Smooth
			a.usage.Open = true
			publishFrame(tt)
			if v.active {
				t.Fatal("chat remained active while hidden")
			}
			appendChatRecord(t, v.path, `{"type":"assistant","uuid":"backlog","message":{"content":"Reply recorded while away"}}`)
			a.hideUsage()
			publishFrame(tt)
			waitUI(t, tt, func() bool {
				if v.list.FollowAnimation != nil {
					t.Fatal("returning to a chat animated the backlog")
				}
				_, ok := v.ids["backlog:0"]
				return ok && len(v.pending) == 0
			})
			if atEnd {
				if !v.list.AtEnd() {
					t.Fatal("returning to the latest did not snap to the new tail")
				}
			} else if now, _ := v.list.Visible(); now != first || v.list.AtEnd() {
				t.Fatalf("returning changed the reading position: %d -> %d", first, now)
			}
		})
	}
}
