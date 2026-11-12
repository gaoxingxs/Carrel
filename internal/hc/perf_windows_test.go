//go:build windows

package hc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"agentdesk/internal/agentproc"
	"github.com/egoist/mygo/plugins/terminal"
	"golang.org/x/sys/windows"
)

var memInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

type memCounters struct {
	cb                                                           uint32
	pageFaults                                                   uint32
	peakWorkingSet, workingSet                                   uintptr
	quotaPeakPaged, quotaPaged, quotaPeakNonPaged, quotaNonPaged uintptr
	pagefile, peakPagefile, private                              uintptr
}

func memory(pid int) (ws, private uint64) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, 0
	}
	defer windows.CloseHandle(h)
	var m memCounters
	m.cb = uint32(unsafe.Sizeof(m))
	if r, _, _ := memInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); r == 0 {
		return 0, 0
	}
	return uint64(m.workingSet), uint64(m.private)
}

// treeMemory sums the roots and every descendant of them.
func treeMemory(roots ...int) (ws, private uint64, count int) {
	procs, _ := agentproc.Snapshot()
	in := map[int]bool{}
	for _, r := range roots {
		in[r] = true
	}
	for changed := true; changed; {
		changed = false
		for _, p := range procs {
			if !in[p.PID] && in[p.Parent] && p.PID != p.Parent {
				in[p.PID], changed = true, true
			}
		}
	}
	for pid := range in {
		w, pr := memory(pid)
		ws += w
		private += pr
		count++
	}
	return
}

func waitText(term *terminal.Terminal, marker string, n int, timeout time.Duration) bool {
	return waitTextEvery(term, marker, n, timeout, 500*time.Microsecond)
}

func waitTextEvery(term *terminal.Terminal, marker string, n int, timeout, every time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Count(term.Text(), marker) >= n {
			return true
		}
		time.Sleep(every)
	}
	return false
}

type backend struct {
	name string
	open func(t *testing.T) *terminal.Terminal
}

func TestCompareLocalAndCore(t *testing.T) {
	big := filepath.Join(t.TempDir(), "big.txt") // before connect: removed after the terminals end
	c := connect(t)
	ctx := context.Background()
	var status struct {
		PID    int `json:"pid"`
		Holder struct {
			PID int `json:"pid"`
		} `json:"holder"`
	}
	if err := c.Call(ctx, "server.status", map[string]any{}, &status); err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("0123456789abcdef", 6) + "\r\n"
	if err := os.WriteFile(big, []byte(strings.Repeat(line, 2<<20/len(line))), 0600); err != nil {
		t.Fatal(err)
	}
	backends := []backend{
		{"local ConPTY", func(t *testing.T) *terminal.Terminal {
			term, err := terminal.New(terminal.Options{Command: shellArgv(), NoBlink: true, Scrollback: 2 << 20})
			if err != nil {
				t.Fatal(err)
			}
			return term
		}},
		{"herdr-core", func(t *testing.T) *terminal.Terminal {
			tm, err := c.Run(ctx, RunOptions{Argv: shellArgv(), Labels: spike, Size: &Size{120, 32}})
			if err != nil {
				t.Fatal(err)
			}
			s, err := c.Attach(ctx, tm.Address, 120, 32, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			term, err := terminal.New(terminal.Options{Conn: s, NoBlink: true, Scrollback: 2 << 20})
			if err != nil {
				t.Fatal(err)
			}
			return term
		}},
	}
	self := os.Getpid()
	for _, b := range backends {
		runtimeWS, _ := memory(self)
		localWS, localPrivate, _ := treeMemory(self)
		coreWS, corePrivate, _ := treeMemory(status.PID, status.Holder.PID)

		var terms []*terminal.Terminal
		for range 5 {
			term := b.open(t)
			terms = append(terms, term)
			if !waitText(term, "PS ", 1, 15*time.Second) {
				t.Fatalf("%s: no prompt", b.name)
			}
		}
		time.Sleep(2 * time.Second)
		ws2, private2, _ := treeMemory(self)
		cws2, cprivate2, _ := treeMemory(status.PID, status.Holder.PID)
		selfWS, _ := memory(self)

		term := terms[0]
		var lat []time.Duration
		for i := range 30 {
			marker := fmt.Sprintf("LAT%03d", i)
			start := time.Now()
			term.Send([]byte("echo " + marker + "\r"))
			if !waitText(term, marker, 2, 5*time.Second) {
				t.Fatalf("%s: echo %d lost", b.name, i)
			}
			lat = append(lat, time.Since(start))
		}
		slices.Sort(lat)

		start := time.Now()
		term.Send([]byte("cmd /c type \"" + big + "\"; echo ('THROUGHPUT_' + 'DONE')\r")) // the typed line must not match
		if !waitTextEvery(term, "THROUGHPUT_DONE", 1, 120*time.Second, 25*time.Millisecond) {
			t.Fatalf("%s: output did not finish", b.name)
		}
		elapsed := time.Since(start)

		t.Logf("%-12s echo p50 %v p90 %v max %v | 2 MiB output %v (%.2f MiB/s)", b.name,
			lat[len(lat)/2].Round(100*time.Microsecond), lat[len(lat)*9/10].Round(100*time.Microsecond), lat[len(lat)-1].Round(100*time.Microsecond),
			elapsed.Round(time.Millisecond), 2/elapsed.Seconds())
		t.Logf("%-12s 5 idle shells: app tree +%.1f MiB WS / +%.1f MiB private (app process itself +%.1f MiB WS); core+holder tree +%.1f MiB WS / +%.1f MiB private",
			b.name, mib(ws2-localWS), mib(private2-localPrivate), mib(selfWS-runtimeWS), mib(cws2-coreWS), mib(cprivate2-corePrivate))
		for _, term := range terms {
			_ = term.Close()
		}
		time.Sleep(time.Second)
	}
}

func mib(n uint64) float64 { return float64(int64(n)) / (1 << 20) }
