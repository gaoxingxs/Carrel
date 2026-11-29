package desktop

import (
	"slices"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

func operationLabel(action string) string {
	switch action {
	case "create":
		return T("New session")
	case "stop":
		return T("Stop process")
	case "resume":
		return T("Resume")
	default:
		return T("Restart")
	}
}

func operationStateLabel(state string) string {
	switch state {
	case "sending":
		return T("Submitting…")
	case "accepted":
		return T("Accepted")
	case "executing":
		return T("Executing…")
	case "succeeded":
		return T("Succeeded")
	case "failed":
		return T("Failed")
	default:
		return T("Outcome unknown. Check the session state before starting another operation.")
	}
}

func (a *App) deviceOperationStatus(c *ui.Context, v *deviceView) {
	if v.operationErr != "" {
		ui.Text(c, v.operationErr).FontSize(textBody).TextColor(red)
	}
	p := v.operation
	if p == nil {
		return
	}
	ui.Row(c.Key("device-operation-status")).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, operationLabel(p.request.Operation.Action)+" · "+operationStateLabel(p.state)).FontSize(textBody).Grow(1).MinWidth(0).Tooltip(p.err)
		if p.err != "" {
			ui.Text(c, p.err).FontSize(textSmall).TextColor(red).MaxWidth(220)
		}
		if p.state == "succeeded" && p.result.SessionID != "" {
			for _, e := range v.entries {
				if e.Kind == "session" && e.ID == p.result.SessionID {
					button(c, "open-operation-result", T("Open")).OnClick(func() { v.project, v.checkout, v.session = e.Project, e.Checkout, e.ID })
					break
				}
			}
		}
		if p.state == "succeeded" || p.state == "failed" || p.state == "unknown" {
			button(c, "review-operation", T("Reviewed result")).Disabled(p.saving).OnClick(func() { a.reviewDeviceOperation(v) })
		}
	})
}

func (a *App) deviceOperationControls(c *ui.Context, v *deviceView, e remote.DirectoryEntry) {
	if !slices.Contains(v.capabilities, remote.CapabilityOperations) {
		ui.Text(c, T("This device does not support session lifecycle operations")).FontSize(textSmall).TextColor(muted)
		return
	}
	can := a.deviceCanOperate(v)
	if e.Kind == "session" {
		ui.Row(c.Key("device-session-actions")).Gap(8).Children(func() {
			if e.State == "running" || e.State == "starting" || e.State == "unknown" {
				button(c, "remote-stop", T("Stop process")).Disabled(!can || e.State != "running" || v.stopPreview != nil).OnClick(func() { a.previewDeviceStop(v, e) })
			} else if e.Resume == "resume" || e.Resume == "restart" {
				button(c, "remote-resume", operationLabel(e.Resume)).Disabled(!can || e.State != "stopped").OnClick(func() { a.submitDeviceOperation(v, remote.Operation{Action: e.Resume, SessionID: e.ID}) })
			}
			button(c, "remote-detach", T("Close view")).OnClick(func() { v.session = ""; a.syncDeviceConversation() })
		})
		return
	}
	var choices []string
	labels := map[string]string{}
	var checkouts []remote.DirectoryEntry
	for _, entry := range v.entries {
		if entry.Kind == "checkout" && (e.Kind == "checkout" && entry.ID == e.ID || e.Kind == "project" && entry.Project == e.ID) {
			checkouts = append(checkouts, entry)
			choices = append(choices, entry.ID)
			labels[entry.ID] = entry.Name
		}
	}
	if !slices.ContainsFunc(checkouts, func(c remote.DirectoryEntry) bool { return c.ID == v.createCheckout }) {
		v.createCheckout = ""
		if len(checkouts) > 0 {
			v.createCheckout = checkouts[0].ID
		}
	}
	var checkout remote.DirectoryEntry
	for _, e := range checkouts {
		if e.ID == v.createCheckout {
			checkout = e
		}
	}
	if !slices.Contains(checkout.Launch, v.createAgent) {
		v.createAgent = ""
		if len(checkout.Launch) > 0 {
			v.createAgent = checkout.Launch[0]
		}
	}
	agents := checkout.Launch
	ui.Row(c.Key("remote-create")).Gap(8).AlignItems(ui.Center).Children(func() {
		if e.Kind == "project" {
			dropdownOf(c, "remote-checkout", &v.createCheckout, choices, func(id string) string { return labels[id] }, "").Label(T("Worktree")).Grow(1).MinWidth(0).Disabled(!can)
		}
		dropdownOf(c, "remote-agent", &v.createAgent, agents, agentLabel, "").Label(T("Agent")).Width(160).Disabled(!can || len(agents) == 0)
		primaryButton(c, "remote-create-session", T("New session")).Disabled(!can || checkout.Missing || v.createAgent == "").OnClick(func() {
			a.submitDeviceOperation(v, remote.Operation{Action: "create", Project: checkout.Project, Checkout: checkout.ID, Agent: v.createAgent})
		})
	})
}
