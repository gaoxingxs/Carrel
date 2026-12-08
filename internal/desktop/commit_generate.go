package desktop

import (
	"context"
	"errors"
	"slices"
	"time"

	"carrel/internal/agentexec"
	"carrel/internal/gitrepo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) selectedCommitAgent() string {
	if a.state.CommitMessageAgent != "" {
		return a.state.CommitMessageAgent
	}
	if slices.Contains(agentexec.Names, a.state.LastAgent) && a.agentsFound[a.state.LastAgent] {
		return a.state.LastAgent
	}
	for _, name := range agentexec.Names {
		if a.agentsFound[name] {
			return name
		}
	}
	return agentexec.Names[0]
}

func (a *App) commitGenerationControls(d *commitDraft) {
	modelSection(func() any { return []any{a.selectedCommitAgent(), d.Generating} }, func() {
		selected := a.selectedCommitAgent()
		ui.Row().Key("commit-generation").Style(s.Position(s.Absolute), s.Top(4), s.Right(4), s.Height(26)).Children(func() {
			if d.Generating {
				iconButtonWith("commit-generate-cancel", T("Cancel"), func() { spinner(14) }).Style(s.Width(26), s.Height(26)).OnClick(modelAction(d.cancelGeneration))
			} else {
				// Do not disable on a.loading: background watcher refreshes are read-only
				// and generateCommitMessage reads and verifies its own index snapshot.
				iconButtonWith("commit-generate", T("Generate commit message"), func() {
					mark, _ := brand(selected)
					ui.Icon(mark).Style(s.Width(18), s.Height(18), themeStyle(func() s.Attr { _, col := brand(selected); return s.TextColor(col) }))
				}).Style(s.Width(26), s.Height(26)).Tooltip(selected + " · " + T("Generate commit message")).
					Disabled(modelValue(func() bool {
						staged, conflicts := stagedChanges(a.git.Changes)
						return a.gitWriting() || staged == 0 || conflicts
					})).OnClick(modelAction(a.generateCommitMessage))
			}
			iconButton("commit-agent", "down", T("Commit message agent")).Style(s.Width(20), s.Height(26)).Disabled(modelValue(func() bool {
				return d.Generating || d.Busy
			})).
				PopoverMenuButton(func(m *ui.Menu) {
					for _, name := range agentexec.Names {
						markedItem(m, name, name).Radio(name == selected).OnClick(modelAction(func() {
							a.state.CommitMessageAgent = name
							a.save()
						}))
					}
				}, menuLook(ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: s.End}}))
		})
	})
}

func (d *commitDraft) cancelGeneration() {
	if d.Cancel != nil {
		d.Cancel()
		d.Cancel = nil
	}
	d.Generation++
	d.Generating = false
}

func (a *App) generateCommitMessage() {
	if a.root == "" || a.gitWriting() {
		return
	}
	d := a.currentCommitDraft()
	if d.Generating || d.Busy {
		return
	}
	name := a.selectedCommitAgent()
	if !slices.Contains(agentexec.Names, name) {
		d.Error = Tf("Commit message generation is not supported for %s", name)
		return
	}
	a.state.CommitMessageAgent = name
	a.save()
	root, language, launch := a.root, a.state.Language, a.agentLaunch(name)
	d.Generating, d.Error = true, ""
	d.Generation++
	request, revision, message := d.Generation, d.Revision, d.Message
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	d.Cancel = cancel
	generate := a.commitGenerator
	if generate == nil {
		generate = agentexec.Generate
	}
	go func() {
		defer cancel()
		snapshot, err := gitrepo.ReadCommitContext(ctx, root)
		var result string
		if err == nil {
			result, err = generate(ctx, name, launch, snapshot.Prompt(language))
		}
		if err == nil {
			var matches bool
			matches, err = snapshot.Matches(ctx, root)
			if err == nil && !matches {
				err = errors.New(T("Staged changes or HEAD changed; generate again"))
			}
		}
		a.post(func() {
			if d.Generation != request {
				return
			}
			d.Generating, d.Cancel = false, nil
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, context.DeadlineExceeded) {
				d.Error = T("Commit message generation timed out")
				return
			}
			if err != nil {
				d.Error = err.Error()
				return
			}
			if d.Revision != revision || d.Message != message {
				d.Error = T("The draft was edited; generated message was not applied")
				return
			}
			d.Message, d.Error = result, ""
			d.Revision++
		})
	}()
}
