package desktop

import (
	"slices"

	"carrel/internal/remote"
	s "github.com/egoist/mygo/style"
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

func (a *App) deviceOperationStatus(v *deviceView) {
	modelShow(
		func() bool {
			return v.operationErr != ""
		}, func() {
			ui.Text(modelValue(func() string {
				return v.operationErr
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), themeStyle(func() s.Attr {
				return s.TextColor(red)
			}))
		})
	modelDynamic(func() *deviceOperation { return v.operation }, func(p *deviceOperation) {
		if p == nil {
			return
		}
		ui.Row().Key("device-operation-status").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(modelValue(func() string {
				return operationLabel(p.request.Operation.Action) + " · " + operationStateLabel(p.state)
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), s.Grow(1), s.MinWidth(0)).Tooltip(modelValue(
				func() string {
					return p.err
				}))
			modelShow(func() bool {
				return p.err != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return p.err
				})).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(red)
				}), s.MaxWidth(220))
			})
			modelSection(func() any { return []any{p.state, p.result.SessionID, slices.Clone(v.entries)} }, func() {
				if p.state == "succeeded" && p.result.SessionID != "" {
					for _, e := range v.entries {
						if e.Kind == "session" && e.ID == p.result.SessionID {
							button("open-operation-result", T("Open")).OnClick(modelAction(func() { v.project, v.checkout, v.session = e.Project, e.Checkout, e.ID }))
							break
						}
					}
				}
			})
			modelShow(func() bool {
				return p.state == "succeeded" || p.state == "failed" || p.state == "unknown"
			}, func() {
				button("review-operation", T("Reviewed result")).Disabled(modelValue(func() bool {
					return p.saving
				})).OnClick(modelAction(func() { a.reviewDeviceOperation(v) }))
			})
		})
	})
}

func (a *App) deviceOperationControls(v *deviceView, e remote.DirectoryEntry) {
	if !slices.Contains(v.capabilities, remote.CapabilityOperations) {
		ui.Text(T("This device does not support session lifecycle operations")).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}))
		return
	}
	can := func() bool { return a.deviceCanOperate(v) }
	if e.Kind == "session" {
		ui.Row().Key("device-session-actions").Style(s.Gap(8)).Children(func() {
			if e.State == "running" || e.State == "starting" || e.State == "unknown" {
				button("remote-stop", T("Stop process")).Disabled(modelValue(func() bool {
					return !can() || e.State != "running" || v.stopPreview != nil
				})).OnClick(modelAction(func() { a.previewDeviceStop(v, e) }))
			} else if e.Resume == "resume" || e.Resume == "restart" {
				button("remote-resume", operationLabel(e.Resume)).Disabled(modelValue(func() bool { return !can() || e.State != "stopped" })).OnClick(modelAction(func() { a.submitDeviceOperation(v, remote.Operation{Action: e.Resume, SessionID: e.ID}) }))
			}
			button("remote-detach", T("Close view")).OnClick(modelAction(func() { v.session = ""; a.syncDeviceConversation() }))
		})
		return
	}
	modelSection(func() any { return []any{v.createCheckout, slices.Clone(v.entries)} }, func() {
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
		ui.Row().Key("remote-create").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if e.Kind == "project" {
				dropdownOf("remote-checkout", &v.createCheckout, choices, func(id string) string { return labels[id] }, "").Label(T("Worktree")).Style(s.Grow(1), s.MinWidth(0)).Disabled(modelValue(func() bool { return !can() }))
			}
			dropdownOf("remote-agent", &v.createAgent, agents, agentLabel, "").Label(T("Agent")).Style(s.Width(160)).Disabled(modelValue(func() bool { return !can() || len(agents) == 0 }))
			primaryButton("remote-create-session", T("New session")).Disabled(modelValue(func() bool {
				return !can() || checkout.Missing || v.createAgent == ""
			})).OnClick(modelAction(func() {
				a.submitDeviceOperation(v, remote.Operation{Action: "create", Project: checkout.Project, Checkout: checkout.ID, Agent: v.createAgent})
			}))
		})
	})
}
