package desktop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"carrel/internal/remote"
)

// Device navigation never writes remote entities into workspace.State. All
// network/disk work happens in workers; these fields belong to the UI thread.
type deviceState struct {
	store            *remote.Connections
	loaded           bool
	err              string
	targets          []remote.Target
	selected, choice string
	views            map[string]*deviceView
	run              *deviceRun
	form             *deviceForm
	busy             bool
	workers          sync.WaitGroup
}

type deviceRun struct {
	ctx      context.Context
	cancel   context.CancelFunc
	client   *remote.Client // published on the UI thread
	done     chan struct{}
	commands chan deviceCommand
}

type deviceView struct {
	target                        remote.Target
	state                         remote.ConnectionState
	role, epoch, err              string
	generation                    uint64
	capabilities                  []string
	entries                       []remote.DirectoryEntry
	project, checkout, session    string
	folded                        map[string]bool
	showAll                       map[string]bool
	generalCollapsed              bool
	search                        string
	searchOpen                    bool
	searchFocus, searchFocused    bool
	rows                          []deviceRow
	generalRows                   []remote.DirectoryEntry
	runningRows                   []remote.DirectoryEntry
	projectCount                  int
	list                          listView
	chats                         map[string]*deviceConversation
	chatID                        string
	terminal                      *deviceTerminal
	legacyTerminalUsed            bool
	legacyChatUsed                bool
	operation                     *deviceOperation
	operationErr                  string
	stopPreview                   *deviceStopPreview
	highWater                     uint64
	watermarkReady                bool
	watermarkAfter                time.Time
	newChatOpen                   bool
	createProject, createCheckout string
	createAgent, newChatAgent     string
	createPrompt                  string
	createFocusPrompt             bool
	pendingOpenSession            string
	inspector                     deviceInspectorState
}

type deviceRow struct {
	kind   string // "", "more", "less"
	entry  remote.DirectoryEntry
	depth  int
	count  int
	parent string
	branch string
	active bool
}

type deviceForm struct {
	Open                bool
	id, name, link, err string
	working             bool
	cancel              context.CancelFunc
}

func (a *App) loadDevices() {
	dir := a.store.Dir
	a.devices.workers.Add(1)
	go func() {
		defer a.devices.workers.Done()
		store, err := remote.OpenConnections(dir)
		var targets []remote.Target
		if err == nil {
			targets = store.List()
		}
		a.post(func() {
			a.devices.loaded = true
			a.devices.store, a.devices.targets = store, targets
			if err != nil {
				a.devices.err = err.Error()
			}
		})
	}()
}

func (a *App) deviceView() *deviceView {
	return a.devices.views[a.devices.selected]
}

func (a *App) stopDevice() {
	if run := a.devices.run; run != nil {
		run.cancel()
		if run.client != nil {
			run.client.Close()
		}
		a.devices.run = nil
	}
	if v := a.deviceView(); v != nil {
		v.stopConversation(true)
		v.stopTerminal()
		v.stopPreview = nil
		v.state = remote.ConnectionOffline
	}
}

func (a *App) selectDevice(id string) {
	d := &a.devices
	if id != "" && !slices.ContainsFunc(d.targets, func(t remote.Target) bool { return t.ID == id }) {
		return
	}
	a.stopDevice()
	d.selected, d.choice = id, id
	if id == "" {
		return
	}
	if d.views == nil {
		d.views = map[string]*deviceView{}
	}
	var target remote.Target
	for _, t := range d.targets {
		if t.ID == id {
			target = t
			break
		}
	}
	v := d.views[id]
	if v == nil {
		v = &deviceView{folded: map[string]bool{}, showAll: map[string]bool{}}
		d.views[id] = v
	}
	v.target, v.state, v.err = target, remote.ConnectionConnecting, ""
	ctx, cancel := context.WithCancel(a.ctx)
	run := &deviceRun{ctx: ctx, cancel: cancel, done: make(chan struct{}), commands: make(chan deviceCommand, 32)}
	d.run = run
	d.workers.Add(1)
	go func() { defer d.workers.Done(); a.readDevice(run, d.store, target) }()
}

// At most one UI delivery is outstanding. Recheck the run and the encrypted
// connection generation inside the callback, after any user device switch.
func (a *App) postDevice(run *deviceRun, generation uint64, fn func(*deviceView)) bool {
	done := make(chan struct{})
	a.post(func() {
		defer close(done)
		if a.devices.run != run || run.ctx.Err() != nil {
			return
		}
		if generation != 0 && (run.client == nil || !run.client.Current(generation)) {
			return
		}
		if v := a.deviceView(); v != nil {
			fn(v)
		}
	})
	select {
	case <-done:
		return run.ctx.Err() == nil
	case <-run.ctx.Done():
		return false
	}
}

func (a *App) readDevice(run *deviceRun, store *remote.Connections, target remote.Target) {
	defer close(run.done)
	pending, pendingErr := store.PendingOperation(target.ID)
	if !a.postDevice(run, 0, func(v *deviceView) {
		if pendingErr != nil {
			v.operationErr = pendingErr.Error()
		} else {
			v.operationErr = ""
		}
		if pending != nil && v.operation == nil {
			v.operation = &deviceOperation{request: *pending, state: "unknown"}
		}
	}) {
		return
	}
	identity, err := store.Identity(target.ID)
	if err != nil {
		a.postDevice(run, 0, func(v *deviceView) { v.state, v.err = remote.ConnectionUnpaired, err.Error() })
		return
	}
	client, err := remote.NewClient(run.ctx, remote.ClientOptions{Target: target, Identity: identity, Label: "Carrel desktop"})
	if err != nil {
		a.postDevice(run, 0, func(v *deviceView) { v.state, v.err = remote.ConnectionRefused, err.Error() })
		return
	}
	defer func() { client.Close(); <-client.Done() }()
	if !a.postDevice(run, 0, func(*deviceView) { run.client = client }) {
		return
	}
	writerDone := make(chan struct{})
	go func() { defer close(writerDone); a.writeDevice(run, client) }()
	defer func() { run.cancel(); <-writerDone }()
	var generation, revision, serial uint64
	var epoch, token string
	var capabilities []string
	var collector deviceDirectory
	var online, waiting bool
	next, deadline := time.Now(), time.Now()
	for run.ctx.Err() == nil {
		if online && slices.Contains(capabilities, remote.CapabilityDirectory) && ((!waiting && !time.Now().Before(next)) || waiting && time.Now().After(deadline)) {
			if waiting {
				revision = 0
			}
			serial++
			token = fmt.Sprintf("directory-%d", serial)
			collector = deviceDirectory{}
			if client.Send(run.ctx, generation, remote.Request{T: "directory", Token: token, Since: revision}) != nil {
				online = false
			} else {
				waiting, deadline = true, time.Now().Add(10*time.Second)
			}
		}
		ctx, cancel := context.WithTimeout(run.ctx, 500*time.Millisecond)
		e, err := client.Next(ctx)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			if !a.postDevice(run, generation, func(*deviceView) { a.syncDeviceConversation() }) {
				return
			}
			continue
		}
		if err != nil {
			return
		}
		if e.State != "" {
			online, waiting = e.State == remote.ConnectionOnline, false
			generation, revision, capabilities = e.Generation, 0, nil
			if e.Welcome != nil {
				epoch, capabilities = e.Welcome.ServerEpoch, e.Welcome.Capabilities
			}
			next = time.Now()
			if !a.postDevice(run, e.Generation, func(v *deviceView) {
				v.stopConversation(false)
				v.stopTerminal()
				v.inspector.resetData()
				v.legacyTerminalUsed, v.legacyChatUsed = false, false
				v.stopPreview = nil
				v.watermarkReady, v.watermarkAfter = false, time.Time{}
				v.highWater = 0
				if p := v.operation; p != nil {
					p.queryAfter = time.Time{}
				}
				v.state, v.generation, v.err = e.State, e.Generation, e.Error
				if e.Welcome != nil {
					v.role, v.epoch, v.capabilities = e.Welcome.Role, epoch, slices.Clone(capabilities)
				}
			}) {
				return
			}
			continue
		}
		var head struct{ T, Role string }
		if json.Unmarshal(e.Message, &head) != nil {
			continue
		}
		switch head.T {
		case "directory":
			var page remote.DirectoryPage
			if json.Unmarshal(e.Message, &page) != nil || !waiting || page.Token != token || page.HostID != target.ID || page.Epoch != epoch {
				continue
			}
			if page.Error != "" {
				waiting, revision, next = false, 0, time.Now().Add(2*time.Second)
				if page.Error != "directory_changed" {
					a.postDevice(run, e.Generation, func(v *deviceView) { v.err = page.Error })
				}
				continue
			}
			if err := collector.add(page, len(e.Message)); err != nil {
				a.postDevice(run, e.Generation, func(v *deviceView) { v.err = err.Error() })
				waiting, next = false, time.Now().Add(10*time.Second)
				continue
			}
			if page.Next != "" {
				if client.Send(run.ctx, generation, remote.Request{T: "directory", Token: token, Since: revision, Revision: page.Revision, Cursor: page.Next}) != nil {
					online = false
				}
				continue
			}
			complete := collector.page
			revision, waiting, next = complete.Revision, false, time.Now().Add(2*time.Second)
			if !a.postDevice(run, e.Generation, func(v *deviceView) {
				v.applyDirectory(complete)
				v.err = ""
				a.tryOpenPendingDeviceSession(v)
				a.syncDeviceInspector(v, false)
			}) {
				return
			}
		case "board":
			if slices.Contains(capabilities, remote.CapabilityDirectory) {
				continue
			}
			var board remote.Board
			if json.Unmarshal(e.Message, &board) == nil {
				entries := legacyDeviceDirectory(board)
				if !a.postDevice(run, e.Generation, func(v *deviceView) {
					v.applyDirectory(remote.DirectoryPage{Reset: true, Entries: entries})
					a.tryOpenPendingDeviceSession(v)
				}) {
					return
				}
			}
		case "role":
			if !a.postDevice(run, e.Generation, func(v *deviceView) { v.role = head.Role }) {
				return
			}
		default:
			if !a.postDevice(run, e.Generation, func(v *deviceView) {
				a.deviceChatMessage(v, e.Message)
				a.deviceOperationMessage(v, e.Message)
				a.deviceTerminalMessage(v, e.Message)
				a.deviceInspectorMessage(v, e.Message)
			}) {
				return
			}
		}
	}
}

// A snapshot is published only after all pages at one revision arrive. Bounds
// also protect the desktop from a paired peer sending an endless cursor chain.
type deviceDirectory struct {
	page    remote.DirectoryPage
	bytes   int
	cursors map[string]bool
}

func (d *deviceDirectory) add(p remote.DirectoryPage, size int) error {
	if d.cursors == nil {
		d.page = p
		d.page.Entries = nil
		d.cursors = map[string]bool{}
	}
	if p.Revision != d.page.Revision || p.Reset != d.page.Reset || d.cursors[p.Next] || d.bytes+size > 16<<20 || len(d.page.Entries)+len(p.Entries) > 50000 {
		return errors.New("invalid or oversized device directory")
	}
	d.cursors[p.Next], d.bytes = true, d.bytes+size
	d.page.Entries = append(d.page.Entries, p.Entries...)
	return nil
}

func (v *deviceView) applyDirectory(p remote.DirectoryPage) {
	if !p.Reset && len(p.Entries)+len(p.Removed)+len(p.Bindings) == 0 {
		return
	}
	if p.Reset {
		v.entries = slices.Clone(p.Entries)
	} else {
		entries := make(map[string]remote.DirectoryEntry, len(v.entries))
		key := func(e remote.DirectoryEntry) string { return e.Kind + ":" + e.ID }
		for _, e := range v.entries {
			entries[key(e)] = e
		}
		for _, e := range p.Removed {
			delete(entries, key(e))
		}
		for _, e := range p.Entries {
			entries[key(e)] = e
		}
		v.entries = make([]remote.DirectoryEntry, 0, len(entries))
		for _, e := range entries {
			v.entries = append(v.entries, e)
		}
	}
	for _, b := range p.Bindings {
		if chat := v.chats[b.From]; chat != nil && v.chats[b.To] == nil {
			delete(v.chats, b.From)
			chat.id = b.To
			chat.generation = 0
			v.chats[b.To] = chat
			if v.chatID == b.From {
				v.chatID = b.To
			}
		}
		if v.session == b.From {
			v.session = b.To
		}
	}
	kindOrder := func(k string) int {
		switch k {
		case "project":
			return 0
		case "checkout":
			return 1
		default:
			return 2
		}
	}
	slices.SortFunc(v.entries, func(a, b remote.DirectoryEntry) int {
		if c := cmp.Compare(kindOrder(a.Kind), kindOrder(b.Kind)); c != 0 {
			return c
		}
		if a.Kind == "session" {
			if c := cmp.Compare(b.Updated, a.Updated); c != 0 {
				return c
			}
		}
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	v.rebuildRows()
}

func (a *App) selectDeviceSession(v *deviceView, e remote.DirectoryEntry) {
	v.newChatOpen = false
	v.project, v.checkout, v.session = e.Project, e.Checkout, e.ID
	v.rebuildRows()
	a.syncDeviceConversation()
	a.syncDeviceInspector(v, false)
}

func (a *App) selectDeviceProject(v *deviceView, projectID string) {
	v.newChatOpen = false
	v.project, v.checkout, v.session = projectID, "", ""
	v.rebuildRows()
	a.syncDeviceConversation()
	a.syncDeviceInspector(v, false)
}

func (a *App) selectDeviceCheckout(v *deviceView, projectID, checkoutID string) {
	v.newChatOpen = false
	v.project, v.checkout, v.session = projectID, checkoutID, ""
	v.rebuildRows()
	a.syncDeviceConversation()
	a.syncDeviceInspector(v, false)
}

func (a *App) openDeviceNewChat(v *deviceView, projectID, checkoutID string) {
	v.newChatOpen = true
	v.createFocusPrompt = true
	if projectID != "" {
		v.createProject = projectID
	}
	if checkoutID != "" {
		v.createCheckout = checkoutID
	} else if projectID != "" {
		v.createCheckout = ""
	}
}

func (a *App) tryOpenPendingDeviceSession(v *deviceView) {
	if v == nil || v.pendingOpenSession == "" {
		return
	}
	for _, e := range v.entries {
		if e.Kind == "session" && e.ID == v.pendingOpenSession {
			v.pendingOpenSession = ""
			a.selectDeviceSession(v, e)
			return
		}
	}
}

func legacyDeviceDirectory(b remote.Board) []remote.DirectoryEntry {
	entries := make([]remote.DirectoryEntry, 0, len(b.Projects)+len(b.Agents))
	for _, p := range b.Projects {
		entries = append(entries, remote.DirectoryEntry{Kind: "project", ID: p.ID, Name: p.Name, Path: p.Path, Branch: p.Branch})
	}
	for _, s := range b.Agents {
		entries = append(entries, remote.DirectoryEntry{Kind: "session", ID: s.ID, TerminalID: s.ID, Project: s.ProjectID, Name: s.Name, Agent: s.Agent, State: "running", Chat: s.Capabilities.Conversation, Terminal: "preview"})
	}
	return entries
}

func (a *App) editDevice(id string) {
	if a.devices.busy {
		return
	}
	f := &deviceForm{Open: true, id: id}
	for _, t := range a.devices.targets {
		if t.ID == id {
			f.name, f.link = t.Name, t.Endpoint
		}
	}
	a.devices.form = f
}

func (a *App) connectDeviceForm() {
	d, f := &a.devices, a.devices.form
	if f == nil || f.working || d.store == nil || d.busy {
		return
	}
	var target remote.Target
	var code string
	if f.id != "" {
		for _, t := range d.targets {
			if t.ID == f.id {
				target = t
				break
			}
		}
	}
	if f.id == "" || strings.Contains(f.link, "#") {
		pair, err := remote.ParsePairingLink(f.link)
		if err != nil {
			f.err = T("Paste a valid device pairing link")
			return
		}
		if f.id != "" && !bytes.Equal(target.PublicKey, pair.PublicKey) {
			f.err = T("Device identity changed")
			return
		}
		target.Endpoint, target.PublicKey, target.ID, code = pair.Endpoint, pair.PublicKey, remote.HostIdentity(pair.PublicKey), pair.Code
	} else {
		endpoint, err := remote.NormalizeEndpoint(f.link)
		if err != nil {
			f.err = T("Enter a valid device address")
			return
		}
		target.Endpoint = endpoint
	}
	target.Name = strings.TrimSpace(f.name)
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	f.cancel, f.working, f.err, d.busy = cancel, true, "", true
	store := d.store
	d.workers.Add(1)
	go func() {
		defer d.workers.Done()
		defer cancel()
		identity, err := store.PairingIdentity(target.PublicKey)
		var client *remote.Client
		if err == nil {
			client, err = remote.NewClient(ctx, remote.ClientOptions{Target: target, Identity: identity, Code: code, Label: "Carrel desktop"})
		}
		if err == nil {
			defer func() { client.Close(); <-client.Done() }()
			for {
				var e remote.ClientEvent
				e, err = client.Next(ctx)
				if err != nil {
					break
				}
				if e.State == remote.ConnectionOnline {
					target.Name = cmp.Or(target.Name, e.Welcome.Name, target.Endpoint)
					if err = ctx.Err(); err == nil {
						err = store.Remember(target, target.PublicKey)
					}
					break
				}
				if e.State != "" && e.State != remote.ConnectionConnecting {
					err = errors.New(deviceStateLabel(e.State))
					break
				}
			}
		}
		targets := store.List()
		a.post(func() {
			d.busy, f.working = false, false
			d.targets = targets
			if a.devices.form != f || !f.Open {
				return
			}
			if err != nil {
				f.err = err.Error()
				return
			}
			f.Open, f.link = false, ""
			a.selectDevice(target.ID)
		})
	}()
}

func (a *App) forgetDevice(id string) {
	d := &a.devices
	if d.busy || d.store == nil {
		return
	}
	d.busy = true
	store := d.store
	d.workers.Add(1)
	go func() {
		defer d.workers.Done()
		err := store.Forget(id)
		targets := store.List()
		a.post(func() {
			d.busy = false
			if err != nil {
				a.notify(err.Error())
				return
			}
			if d.selected == id {
				a.selectDevice("")
			}
			d.targets = targets
			delete(d.views, id)
		})
	}()
}

func deviceStateLabel(state remote.ConnectionState) string {
	switch state {
	case remote.ConnectionOnline:
		return T("Connected")
	case remote.ConnectionConnecting:
		return T("Connecting…")
	case remote.ConnectionUnpaired:
		return T("Pairing required")
	case remote.ConnectionRevoked:
		return T("Access revoked")
	case remote.ConnectionIdentityChanged:
		return T("Device identity changed")
	case remote.ConnectionRefused:
		return T("Connection refused")
	default:
		return T("Offline")
	}
}

// selectedEntry resolves the latest directory metadata without replacing a
// terminal or conversation when only its name or running state changes.
func (v *deviceView) selectedEntry() remote.DirectoryEntry {
	for _, e := range v.entries {
		if e.Kind == "session" && e.ID == v.session || v.session == "" && e.Kind == "checkout" && e.ID == v.checkout || v.session == "" && v.checkout == "" && e.Kind == "project" && e.ID == v.project {
			return e
		}
	}
	return remote.DirectoryEntry{}
}
