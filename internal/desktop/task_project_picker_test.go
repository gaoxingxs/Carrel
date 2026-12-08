package desktop

import (
	"testing"

	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTaskProjectSearch(t *testing.T) {
	ui.TakeTurn(t)
	for _, where := range []string{"capture", "edit", "start"} {
		t.Run(where, func(t *testing.T) {
			taskEnglish(t)
			a := testApp(t)
			a.state.Projects = []workspace.Project{
				{ID: "a", Name: "Alpha", Root: t.TempDir()},
				{ID: "b", Name: "中文 Portal", Root: t.TempDir()},
				{ID: "c", Name: "Other", Root: t.TempDir()},
			}
			a.tasks.Project = "a"
			a.showTasks()
			id := a.addTask("Search project", "", 0, "a")
			label := "Task project"
			selected := &a.tasks.Project
			switch where {
			case "edit":
				a.editTask(id, 0)
				label, selected = "Project", &a.taskEdit.ProjectID
			case "start":
				a.openTaskStart(id)
				selected = &a.taskStart.ProjectID
			}
			tt := newTester(t, a.view, 1200, 780)
			search := func(q string) {
				t.Helper()
				in, ok := tt.AccessByRole(ui.RoleComboBox, label)
				if !ok {
					t.Fatalf("editable project picker missing: %s", label)
				}
				tt.ClickAt(ui.Point{X: in.Bounds.X + in.Bounds.W/2, Y: in.Bounds.Y + in.Bounds.H/2})
				tt.Type(q)
				publishFrame(tt)
			}
			search("pOrTaL")
			if _, ok := tt.AccessByRole(ui.RoleListItem, "Alpha"); ok {
				t.Fatal("unmatched project still offered")
			}
			if _, ok := tt.AccessByRole(ui.RoleListItem, "中文 Portal"); !ok {
				t.Fatal("case-insensitive match not offered")
			}
			if *selected != "a" {
				t.Fatal("typing changed the project before choosing")
			}
			tt.Key(0, ui.KeyEnter)
			if *selected != "b" {
				t.Fatalf("Enter selected %q", *selected)
			}
			search("does not exist")
			if !tt.HasText("No matches") {
				t.Fatal("empty search feedback missing")
			}
			tt.Key(0, ui.KeyEnter)
			if *selected != "b" {
				t.Fatal("unknown input changed project")
			}
			tt.Key(0, ui.KeyEscape)
			in, _ := tt.AccessByRole(ui.RoleComboBox, label)
			if in.Value != "中文 Portal" {
				t.Fatalf("Escape did not restore the selected label: %q", in.Value)
			}
			search("中文")
			option, ok := tt.AccessByRole(ui.RoleListItem, "中文 Portal")
			if !ok {
				t.Fatal("Chinese match missing")
			}
			tt.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
			if *selected != "b" {
				t.Fatal("click did not retain project ID")
			}
			if where == "edit" {
				a.taskEdit.Open = false
				publishFrame(tt)
				a.editTask(id, 0)
				publishFrame(tt)
				in, _ := tt.AccessByRole(ui.RoleComboBox, label)
				if in.Value != "Alpha" {
					t.Fatalf("reopened editor kept old search: %q", in.Value)
				}
			}
			if where == "start" {
				a.taskStart.Busy = true
				publishFrame(tt)
				search("Alpha")
				tt.Key(0, ui.KeyEnter)
				if *selected != "b" {
					t.Fatal("busy picker allowed a change")
				}
				a.taskStart.Busy = false
			}
		})
	}
}

func TestTaskProjectSearchDuplicateNames(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{
		{ID: "first", Name: "Same", Root: "C:/one"},
		{ID: "second", Name: "Same", Root: "D:/two"},
	}
	tt := newTester(t, func() {
		a.taskProjectPicker("project", "Project", &a.tasks.Project, false).Style(s.Width(350))
	}, 600, 400)
	click(t, tt, "Project")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("two")
	tt.Key(0, ui.KeyEnter)
	if a.tasks.Project != "second" {
		t.Fatalf("duplicate project chosen by label instead of ID: %q", a.tasks.Project)
	}
	click(t, tt, "Project")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("No project")
	tt.Key(0, ui.KeyEnter)
	if a.tasks.Project != "" {
		t.Fatal("could not clear project")
	}
}
