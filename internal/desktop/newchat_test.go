package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"carrel/internal/agentadapters/opencode/testfixture"
	"carrel/internal/agentproc"
	"github.com/egoist/mygo/ui"
)

func TestNewChatAdaptersSendAndStaleProcess(t *testing.T) {
	ui.TakeTurn(t)
	for _, agent := range []string{"OpenCode", "Antigravity CLI"} {
		t.Run(agent, func(t *testing.T) {
			a, id, conn := chatFixture(t, 0)
			a.state.Sessions[0].Agent = agent
			a.live[id].Detected.Name = agent
			path := a.state.Sessions[0].SourcePath
			var write func(int, string)
			if agent == "OpenCode" {
				db, source := testfixture.Users(t, "first")
				a.state.Sessions[0].SourcePath = source
				write = func(n int, text string) {
					testfixture.V2(t, db, fmt.Sprint(n), n+1, "user", map[string]string{"text": text})
				}
			} else {
				write = func(n int, text string) {
					b, _ := json.Marshal(map[string]any{"step_index": n, "type": "USER_INPUT", "source": "USER_EXPLICIT", "content": text})
					f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
					if err != nil {
						t.Error(err)
						return
					}
					_, err = f.Write(append(b, '\n'))
					f.Close()
					if err != nil {
						t.Error(err)
					}
				}
				write(0, "first")
			}
			var pending strings.Builder
			n := 1
			conn.onWrite = func(data []byte) {
				pending.Write(data)
				if string(data) != "\r" {
					return
				}
				text := strings.TrimSuffix(strings.TrimPrefix(pending.String(), "\x1b[200~"), "\x1b[201~\r")
				pending.Reset()
				write(n, text)
				n++
			}
			tt := newTester(t, a.view, 1100, 760)
			v := waitChat(t, a, id, tt, 1)
			if !a.sendChat(id, v, "中文第一行\nsecond line") {
				t.Fatal("send rejected")
			}
			waitUI(t, tt, func() bool { return !v.sending && len(v.outbox) == 0 })
			if typedInput(conn) != "\x1b[200~中文第一行\rsecond line\x1b[201~\r" {
				t.Fatal("paste transport changed")
			}
			a.chatInputCheck = func(agentproc.Agent) bool { return false }
			a.sendChat(id, v, "must stay local")
			waitUI(t, tt, func() bool { return !v.sending })
			if len(v.outbox) != 1 || v.outbox[0].state != outFailed || strings.Contains(typedInput(conn), "must stay local") {
				t.Fatal("stale process protection")
			}
		})
	}
}
