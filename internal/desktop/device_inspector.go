package desktop

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"

	"carrel/internal/remote"
	"carrel/internal/workspace"
)

type deviceInspectorState struct {
	open           bool
	tab            string // "files", "changes", "graph"
	targetProject  string
	targetCheckout string
	tokenSeq       uint64

	dirPath     string
	dirToken    string
	dirLoading  bool
	dirLoaded   bool
	dirErr      string
	entries     []remote.FileEntry
	filePath    string
	fileToken   string
	fileLoading bool
	fileErr     string
	fileContent *remote.FileContent

	statusToken   string
	statusLoading bool
	statusLoaded  bool
	statusErr     string
	status        remote.GitStatus
	diffPath      string
	diffStaged    bool
	diffToken     string
	diffLoading   bool
	diffErr       string
	diffText      string
	diffTruncated bool

	graphToken    string
	graphLoading  bool
	graphLoaded   bool
	graphErr      string
	commits       []remote.GitCommit
	commitHash    string
	commitToken   string
	commitLoading bool
	commitErr     string
	commitDetail  *remote.GitCommitDetail
}

func (v *deviceView) inspectorTarget() (project, checkout string) {
	if v.project != "" && !workspace.IsGeneralProject(v.project) {
		checkout := v.checkout
		if checkout == "" {
			checkout = workspace.CheckoutKey(v.project, "")
		}
		return v.project, checkout
	}
	for _, e := range v.entries {
		if e.Kind == "project" && !workspace.IsGeneralProject(e.ID) {
			return e.ID, workspace.CheckoutKey(e.ID, "")
		}
	}
	return "", ""
}

func (ins *deviceInspectorState) nextToken(prefix string) string {
	ins.tokenSeq++
	return fmt.Sprintf("%s-%d", prefix, ins.tokenSeq)
}

func (ins *deviceInspectorState) resetData() {
	ins.dirPath, ins.dirToken, ins.dirLoading, ins.dirLoaded, ins.dirErr, ins.entries = "", "", false, false, "", nil
	ins.filePath, ins.fileToken, ins.fileLoading, ins.fileErr, ins.fileContent = "", "", false, "", nil
	ins.statusToken, ins.statusLoading, ins.statusLoaded, ins.statusErr, ins.status = "", false, false, "", remote.GitStatus{}
	ins.diffPath, ins.diffStaged, ins.diffToken, ins.diffLoading, ins.diffErr, ins.diffText, ins.diffTruncated = "", false, "", false, "", "", false
	ins.graphToken, ins.graphLoading, ins.graphLoaded, ins.graphErr, ins.commits = "", false, false, "", nil
	ins.commitHash, ins.commitToken, ins.commitLoading, ins.commitErr, ins.commitDetail = "", "", false, "", nil
}

func (a *App) toggleDeviceInspector(v *deviceView) {
	if v == nil {
		return
	}
	v.inspector.open = !v.inspector.open
	if v.inspector.tab == "" {
		v.inspector.tab = "files"
	}
	if v.inspector.open {
		a.syncDeviceInspector(v, true)
	}
}

func (a *App) setDeviceInspectorTab(v *deviceView, tab string) {
	if v == nil {
		return
	}
	v.inspector.tab = tab
	a.syncDeviceInspector(v, false)
}

func (a *App) syncDeviceInspector(v *deviceView, force bool) {
	if v == nil {
		return
	}
	ins := &v.inspector
	if ins.tab == "" {
		ins.tab = "files"
	}
	proj, checkout := v.inspectorTarget()
	changed := proj != ins.targetProject || checkout != ins.targetCheckout
	if changed {
		ins.targetProject, ins.targetCheckout = proj, checkout
		ins.resetData()
	}
	if !ins.open || v.state != remote.ConnectionOnline || a.devices.run == nil || proj == "" {
		return
	}
	switch ins.tab {
	case "files":
		if !slices.Contains(v.capabilities, remote.CapabilityFiles) {
			return
		}
		if force || changed || (!ins.dirLoaded && !ins.dirLoading && ins.dirErr == "") {
			a.requestDeviceFilesList(v, ins.dirPath)
		}
	case "changes":
		if !slices.Contains(v.capabilities, remote.CapabilityGit) {
			return
		}
		if force || changed || (!ins.statusLoaded && !ins.statusLoading && ins.statusErr == "") {
			a.requestDeviceGitStatus(v)
		}
	case "graph":
		if !slices.Contains(v.capabilities, remote.CapabilityGit) {
			return
		}
		if force || changed || (!ins.graphLoaded && !ins.graphLoading && ins.graphErr == "") {
			a.requestDeviceGitGraph(v)
		}
	}
}

func (a *App) requestDeviceFilesList(v *deviceView, relPath string) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityFiles) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" {
		return
	}
	ins := &v.inspector
	ins.targetProject, ins.targetCheckout = proj, checkout
	ins.dirPath = relPath
	ins.filePath, ins.fileToken, ins.fileLoading, ins.fileErr, ins.fileContent = "", "", false, "", nil
	tok := ins.nextToken("flist")
	ins.dirToken, ins.dirLoading, ins.dirErr = tok, true, ""
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "files-list",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
		Path:     relPath,
	}}, func(err error) {
		if err != nil && ins.dirToken == tok {
			ins.dirLoading, ins.dirErr = false, err.Error()
		}
	}) {
		ins.dirToken, ins.dirLoading, ins.dirErr = "", false, T("Device connection is busy")
	}
}

func (a *App) requestDeviceFileRead(v *deviceView, relPath string) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityFiles) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" || relPath == "" {
		return
	}
	ins := &v.inspector
	tok := ins.nextToken("fread")
	ins.filePath, ins.fileToken, ins.fileLoading, ins.fileErr, ins.fileContent = relPath, tok, true, "", nil
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "files-read",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
		Path:     relPath,
	}}, func(err error) {
		if err != nil && ins.fileToken == tok {
			ins.fileLoading, ins.fileErr = false, err.Error()
		}
	}) {
		ins.fileToken, ins.fileLoading, ins.fileErr = "", false, T("Device connection is busy")
	}
}

func (a *App) requestDeviceGitStatus(v *deviceView) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityGit) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" {
		return
	}
	ins := &v.inspector
	ins.targetProject, ins.targetCheckout = proj, checkout
	tok := ins.nextToken("gstat")
	ins.statusToken, ins.statusLoading, ins.statusErr = tok, true, ""
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "git-status",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
	}}, func(err error) {
		if err != nil && ins.statusToken == tok {
			ins.statusLoading, ins.statusErr = false, err.Error()
		}
	}) {
		ins.statusToken, ins.statusLoading, ins.statusErr = "", false, T("Device connection is busy")
	}
}

func (a *App) requestDeviceGitDiff(v *deviceView, relPath string, staged bool) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityGit) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" {
		return
	}
	ins := &v.inspector
	tok := ins.nextToken("gdiff")
	ins.diffPath, ins.diffStaged, ins.diffToken, ins.diffLoading, ins.diffErr, ins.diffText, ins.diffTruncated = relPath, staged, tok, true, "", "", false
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "git-diff",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
		Path:     relPath,
		Staged:   staged,
	}}, func(err error) {
		if err != nil && ins.diffToken == tok {
			ins.diffLoading, ins.diffErr = false, err.Error()
		}
	}) {
		ins.diffToken, ins.diffLoading, ins.diffErr = "", false, T("Device connection is busy")
	}
}

func (a *App) requestDeviceGitGraph(v *deviceView) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityGit) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" {
		return
	}
	ins := &v.inspector
	ins.targetProject, ins.targetCheckout = proj, checkout
	tok := ins.nextToken("ggraph")
	ins.graphToken, ins.graphLoading, ins.graphErr = tok, true, ""
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "git-graph",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
		Limit:    80,
	}}, func(err error) {
		if err != nil && ins.graphToken == tok {
			ins.graphLoading, ins.graphErr = false, err.Error()
		}
	}) {
		ins.graphToken, ins.graphLoading, ins.graphErr = "", false, T("Device connection is busy")
	}
}

func (a *App) requestDeviceGitCommit(v *deviceView, hash string) {
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil || !slices.Contains(v.capabilities, remote.CapabilityGit) {
		return
	}
	proj, checkout := v.inspectorTarget()
	if proj == "" || hash == "" {
		return
	}
	ins := &v.inspector
	tok := ins.nextToken("gcommit")
	ins.commitHash, ins.commitToken, ins.commitLoading, ins.commitErr, ins.commitDetail = hash, tok, true, "", nil
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{
		T:        "git-commit",
		Token:    tok,
		Project:  proj,
		Checkout: checkout,
		Hash:     hash,
	}}, func(err error) {
		if err != nil && ins.commitToken == tok {
			ins.commitLoading, ins.commitErr = false, err.Error()
		}
	}) {
		ins.commitToken, ins.commitLoading, ins.commitErr = "", false, T("Device connection is busy")
	}
}

func (a *App) deviceInspectorMessage(v *deviceView, data json.RawMessage) {
	var head struct{ T string }
	if json.Unmarshal(data, &head) != nil {
		return
	}
	ins := &v.inspector
	switch head.T {
	case "files-list":
		var r remote.FilesListResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.dirToken {
			return
		}
		ins.dirLoading, ins.dirLoaded, ins.dirErr, ins.entries = false, true, r.Error, r.Entries
	case "files-read":
		var r remote.FilesReadResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.fileToken {
			return
		}
		ins.fileLoading, ins.fileErr = false, r.Error
		if r.Error == "" {
			fc := r.FileContent
			ins.fileContent = &fc
		}
	case "git-status":
		var r remote.GitStatusResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.statusToken {
			return
		}
		ins.statusLoading, ins.statusLoaded, ins.statusErr, ins.status = false, true, r.Error, r.GitStatus
	case "git-diff":
		var r remote.GitDiffResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.diffToken {
			return
		}
		ins.diffLoading, ins.diffErr, ins.diffText, ins.diffTruncated = false, r.Error, r.Diff, r.Truncated
	case "git-graph":
		var r remote.GitGraphResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.graphToken {
			return
		}
		ins.graphLoading, ins.graphLoaded, ins.graphErr, ins.commits = false, true, r.Error, r.Commits
	case "git-commit":
		var r remote.GitCommitResponse
		if json.Unmarshal(data, &r) != nil || r.HostID != v.target.ID || r.Epoch != v.epoch || r.Token != ins.commitToken {
			return
		}
		ins.commitLoading, ins.commitErr = false, r.Error
		if r.Error == "" {
			d := r.GitCommitDetail
			ins.commitDetail = &d
		}
	}
}

func parentRelPath(p string) string {
	d := path.Dir(p)
	if d == "." || d == "/" {
		return ""
	}
	return d
}
