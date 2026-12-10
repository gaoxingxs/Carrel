package desktop

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
)

type deviceOperation struct {
	request    remote.PendingOperation
	result     remote.OperationResult
	state, err string
	queryAfter time.Time
	saving     bool
}

type deviceStopPreview struct {
	id, run, epoch, token, name string
	generation                  uint64
	expires                     time.Time
}

func (a *App) deviceCanOperate(v *deviceView) bool {
	return a.deviceView() == v && v.state == remote.ConnectionOnline && remote.CanOperate(v.role) && slices.Contains(v.capabilities, remote.CapabilityOperations) && v.watermarkReady && v.operation == nil && v.operationErr == ""
}

func (a *App) deviceOperateBlockReason(v *deviceView) string {
	if v == nil {
		return ""
	}
	if v.state != remote.ConnectionOnline {
		return deviceStateLabel(v.state)
	}
	if !remote.CanOperate(v.role) {
		return T("Watch only")
	}
	if !slices.Contains(v.capabilities, remote.CapabilityOperations) {
		return T("This device does not support session lifecycle operations")
	}
	if v.operationErr != "" {
		return v.operationErr
	}
	if v.operation != nil {
		return operationLabel(v.operation.request.Operation.Action) + " · " + operationStateLabel(v.operation.state)
	}
	if !v.watermarkReady {
		return T("Syncing device state…")
	}
	return ""
}

func (a *App) syncDeviceOperations(v *deviceView) {
	if v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityOperations) {
		return
	}
	now := time.Now()
	if p := v.stopPreview; p != nil && now.After(p.expires) {
		v.stopPreview = nil
		a.notify(T("The device did not respond. Try again."))
	}
	if !v.watermarkReady && now.After(v.watermarkAfter) {
		if a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "receipt", HostID: v.target.ID, Epoch: v.epoch}}, nil) {
			v.watermarkAfter = now.Add(2 * time.Second)
		}
	}
	if p := v.operation; p != nil && !p.saving && (p.state == "unknown" || p.state == "sending" || p.state == "accepted" || p.state == "executing") && now.After(p.queryAfter) {
		if p.request.Epoch != v.epoch {
			p.state, p.err = "unknown", "server_epoch_changed"
			return
		}
		if a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "receipt", HostID: v.target.ID, Epoch: p.request.Epoch, Sequence: p.request.Sequence}}, nil) {
			p.queryAfter = now.Add(2 * time.Second)
		}
	}
}

func (a *App) submitDeviceOperation(v *deviceView, op remote.Operation) {
	if !a.deviceCanOperate(v) || v.highWater >= 1<<53-1 {
		return
	}
	run, generation := a.devices.run, v.generation
	p := &deviceOperation{request: remote.PendingOperation{HostID: v.target.ID, Epoch: v.epoch, Sequence: v.highWater + 1, Digest: op.Digest(), Operation: op}, state: "sending", saving: true}
	v.operation = p
	store := a.devices.store
	a.devices.workers.Add(1)
	go func() {
		defer a.devices.workers.Done()
		err := store.SavePendingOperation(p.request.HostID, &p.request)
		a.post(func() {
			if v.operation != p {
				return
			}
			p.saving = false
			if err != nil {
				p.state, p.err = "failed", err.Error()
				return
			}
			if a.devices.run != run || v.generation != generation || v.epoch != p.request.Epoch || !remote.CanOperate(v.role) {
				p.state = "unknown"
				return
			}
			v.highWater = max(v.highWater, p.request.Sequence)
			r := remote.Request{T: "operate", HostID: p.request.HostID, Epoch: p.request.Epoch, Sequence: p.request.Sequence, Digest: p.request.Digest, Operation: &p.request.Operation}
			if !a.queueDevice(v, run.ctx, []remote.Request{r}, func(err error) {
				if err != nil && v.operation == p && p.state == "sending" {
					p.state, p.err = "unknown", err.Error()
				}
			}) {
				p.state = "unknown"
			}
		})
	}()
}

func (a *App) reviewDeviceOperation(v *deviceView) {
	p := v.operation
	if p == nil || p.saving || p.state == "sending" || p.state == "accepted" || p.state == "executing" {
		return
	}
	p.saving = true
	store := a.devices.store
	hostID := v.target.ID
	a.devices.workers.Add(1)
	go func() {
		defer a.devices.workers.Done()
		err := store.SavePendingOperation(hostID, nil)
		a.post(func() {
			if v.operation != p {
				return
			}
			p.saving = false
			if err != nil {
				p.err = err.Error()
				return
			}
			v.operation = nil
			v.watermarkReady, v.watermarkAfter = false, time.Time{}
		})
	}()
}

func (a *App) previewDeviceStop(v *deviceView, e remote.DirectoryEntry) {
	if !a.deviceCanOperate(v) || e.State != "running" || e.RunID == "" || v.stopPreview != nil {
		return
	}
	p := &deviceStopPreview{id: e.ID, run: e.RunID, epoch: v.epoch, token: workspace.ID(), name: e.Name, generation: v.generation, expires: time.Now().Add(10 * time.Second)}
	v.stopPreview = p
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "stop-preview", HostID: v.target.ID, Epoch: p.epoch, ID: p.id, RunID: p.run, Token: p.token}}, func(err error) {
		if err != nil && v.stopPreview == p {
			v.stopPreview = nil
			a.notify(err.Error())
		}
	}) {
		v.stopPreview = nil
	}
}

func (a *App) deviceOperationMessage(v *deviceView, data json.RawMessage) {
	var head struct{ T string }
	if json.Unmarshal(data, &head) != nil {
		return
	}
	if head.T == "operation" {
		var r remote.OperationReceipt
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.HighWater >= 1<<53 {
			return
		}
		v.highWater = max(v.highWater, r.HighWater)
		if r.State == "watermark" && r.Sequence == 0 {
			v.watermarkReady = true
			return
		}
		p := v.operation
		if p == nil || r.Sequence != p.request.Sequence || r.Epoch != p.request.Epoch {
			return
		}
		if r.Digest != "" && r.Digest != p.request.Digest {
			p.state, p.err = "failed", "sequence_conflict"
			return
		}
		if !slices.Contains([]string{"accepted", "executing", "succeeded", "failed", "unknown"}, r.State) {
			return
		}
		p.state, p.err = r.State, r.Error
		p.result = r.OperationResult
		if r.State == "succeeded" && p.request.Operation.Action == "create" {
			v.createPrompt = ""
			if r.SessionID != "" {
				v.pendingOpenSession = r.SessionID
				a.tryOpenPendingDeviceSession(v)
			}
		}
		return
	}
	if head.T != "stop-preview" {
		return
	}
	var r struct {
		ID, Token, HostID, ServerEpoch, RunID, Error string
		Scope                                        []remote.RunTarget
	}
	if json.Unmarshal(data, &r) != nil {
		return
	}
	p := v.stopPreview
	if p == nil || r.ID != p.id || r.Token != p.token || r.HostID != v.target.ID || r.ServerEpoch != p.epoch || r.RunID != p.run || v.generation != p.generation {
		return
	}
	v.stopPreview = nil
	if r.Error != "" {
		a.notify(r.Error)
		return
	}
	if !a.deviceCanOperate(v) {
		return
	}
	lines := []string{fmt.Sprintf("%s · %s", v.target.Name, p.name), T("Stop this session and all dependent subagents present when the stop executes, including newly started ones? Terminal history is kept.")}
	for _, child := range r.Scope {
		if child.SessionID == p.id {
			continue
		}
		name := child.Name
		if child.OutliveParent {
			name += " · " + T("Keeps running")
		}
		lines = append(lines, name)
	}
	a.ask(strings.Join(lines, "\n"), func() {
		if v.epoch != p.epoch || v.generation != p.generation {
			return
		}
		a.submitDeviceOperation(v, remote.Operation{Action: "stop", SessionID: p.id, RunID: p.run})
	})
}
