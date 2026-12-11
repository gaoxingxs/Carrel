package desktop

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/conversationsearch"
	"carrel/internal/datadir"
	"carrel/internal/gitrepo"
	"carrel/internal/hc"
	"carrel/internal/procjob"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/fsnotify/fsnotify"
)

type treeNode struct {
	workspace.Entry
	Root  string
	Depth int
}

// preview is what the center shows over the terminal: text to read, or a
// document to edit, with its changes when Changes is set. A document's
// lies in a tab of its project, or over the window.
type preview struct {
	Title     string
	Lines     []string
	Doc       *document
	Changes   *editor.DiffState
	ProjectID string
	Worktree  string
}
type liveSession struct {
	Term       *terminal.Terminal
	Running    bool
	History    bool
	ExitCode   int
	SessionID  string
	RunID      string // process instance; reconnecting its view does not replace it
	operation  bool   // a lifecycle operation currently owns this process
	Detected   agentproc.Agent
	DetectedAt time.Time
	transcript string // verified rollout opened by this process; independent of input identity
	Created    time.Time
	// The process the terminal runs: from the core, or found among this
	// process's children for a local terminal.
	ShellPID     int
	localProcess shellProcess // observed PID and creation time of a local PTY
	ShellCwd     string
	shellNames   []string
	// A core terminal: its address, and Lost while the connection is down.
	Conn             *coreConn
	Address          string
	Lost             bool
	labeled          string
	labeledParent    string
	Status           agentStatus
	baseline         baseline
	gen              int
	lastInput        time.Time
	lastSubmit       time.Time
	phoneInput       *phoneInput
	phoneQuestion    bool
	answeredQuestion string
	phoneError       chatErrorState
	StartErr         string // why the program could not start
	// title is what the program titled the terminal; titleBusy that it
	// turned a spinner before it, as an agent at work does. reported: the
	// program reports its own states (OSC 7501), which then win.
	// titled: the state shown was read from the title.
	title             string
	titleBusy, titled bool
	titleRestart      bool // unconfirmed CodeBuddy spinner after a completed turn
	reported          bool
	screenQuestion    bool
	screenResting     agentStatus
	screenMisses      int
	phoneStatus       agentStatus
	phoneFingerprint  string
	phonePrompt       *remote.Prompt
	phonePending      *remote.Alert
	phoneAlertTimer   bool
	phoneAlertActive  bool // an alert may still be pending or retrying on the push server
	phoneEvent        uint64
	phoneRun          string
}
type projectForm struct {
	TaskID                                string // return to this task after adding its first project
	Open                                  bool
	ID, Name, Root, Extra, GroupID, Error string
	Saving                                bool
}
type sessionForm struct {
	Open                              bool
	Name, Agent, Program, Args, Error string
	ParentID, Prompt                  string
}

// historyWrite saves a session's terminal snapshot, or deletes it.
type historyWrite struct {
	ID      string
	Data    []byte
	Version uint64
	Delete  bool
}

type App struct {
	uiModel         *viewModel
	uiContext       atomic.Pointer[ui.Context]
	iconSynced      bool
	iconDark        bool
	iconApply       func(isDark bool, payload []byte)
	searchIndex     *conversationsearch.Index
	contentRevision uint64
	sideSearch      contentSearch
	searchList      listView
	usage           usagePanel
	daily           dailyPanel
	chats           map[string]*chatView
	boardActivity   activityBoard
	// chatIndexes are what the composer completes from (chatIndexFor).
	chatIndexes    map[string]*chatIndex
	chatInputCheck func(agentproc.Agent) bool // nil uses the live process identity
	tasks          taskBoard
	// launchPick is the project the first screen's picker holds, and
	// launchBase the one it held as it was built: they differ once the
	// person chose another.
	launchPick, launchBase string
	taskEdit               taskEditor
	taskStart              taskStartForm
	taskMerge              *taskMergeForm
	codexBriefAllowed      bool // refreshed with CLI discovery, conservatively false until read
	dataDirectory          dataDirectoryForm
	worktrees              worktreeForm
	worktreeProject        *workspace.Project
	worktreeDiscovery      map[string]string
	worktreeContexts       map[checkoutKey]string
	checkoutGroups         map[string][]*checkoutGroup
	checkoutGroupIndex     map[checkoutKey]*checkoutGroup
	checkoutGroupCount     int
	checkoutProjectCount   int
	checkoutCollapsed      map[checkoutKey]bool
	checkoutActivity       map[checkoutKey]activity
	lightbox               *lightbox
	checkoutViews          map[checkoutKey]checkoutView
	viewCheckout           checkoutKey
	mainBranches           map[string]string
	branchChecks           map[string]branchCheck
	branchesLoading        bool
	coreStarting           int
	coreRetiring           map[string]bool

	state            workspace.State
	lifecycle        map[string]bool // stable records currently starting/resuming
	store            *workspace.Store
	win              *mygo.Window
	theme            *ui.Theme
	systemDark       bool
	lastBackdrop     mygo.Vibrancy
	backdropSet      bool
	generalScrollGen uint64
	ctx              context.Context
	cancel           context.CancelFunc
	closing          atomic.Bool
	updates          chan func()
	updateScheduled  atomic.Bool
	saves            chan workspace.State
	saved            chan struct{}
	historyJobs      chan historyWrite
	historyPending   map[string][]byte
	historyVersion   map[string]uint64
	live             map[string]*liveSession
	terminals        []workspace.Session
	catalogRecords   []agents.Record
	catalogLoaded    bool
	discoveryRoots   *agents.Roots
	catalogRefresh   chan struct{}
	core             *hc.Client
	coreFinished     map[string]hc.Terminal
	ending           []*terminal.Terminal // local terminals closed but maybe not yet ended
	coreVersion      string
	coreRunning      bool     // connecting, connected or reconnecting
	legacyKeys       []string // labelLegacy values of the terminals AgentDesk left for this workspace
	coreErr          string   // why the last connection failed
	install          coreInstall
	coreServer       coreServer
	installerArgv    []string // the installer; nil is the official one
	agentsFound      map[string]bool
	pathRefreshed    time.Time
	focused          bool
	badge            int
	alertFn          func(id, title, body string) // nil in tests
	phoneAlertFn     func(remote.Alert)           // test observer; production uses the remote server
	alertDelay       time.Duration
	alerting         map[string]bool
	splitID          string // the terminal beside the one in front
	splitPercent     float32
	changeScope      string // "" the working tree, "session" the agent's own changes
	review           sessionChanges
	reviewRequest    uint64
	reviewCancel     context.CancelFunc
	// changeFolds are the folders folded in the change trees, by scope and
	// path; foldsChanged counts their changes, for the trees kept.
	changeFolds  map[string]bool
	foldsChanged int
	sessionTree  changeRows
	sessionList  listView
	changePanel  changesPanel
	// commit is the commit the graph panel shows, nil for the graph.
	commit         *commitView
	monitorTargets chan []processTarget
	search         string
	// searchOpen shows the sidebar's search field in place of its button;
	// it closes, empty, once focus has been in it and left.
	searchOpen, searchFocus, searchFocused bool
	// open are the projects that list their sessions; the rest fold.
	// unfolded is when each was last opened, as its rows come in.
	open     map[string]bool
	unfolded map[string]time.Time
	// activity is what each project's agents do, and running the sessions
	// whose agents run, both counted each frame; slots and buckets group the
	// sessions by project each frame, kept to reuse.
	activity map[string]activity
	running  map[string]bool
	slots    map[string]int
	buckets  [][]int
	// showAll lists all of a project's sessions, not the latest alone.
	showAll              map[string]bool
	sessionCollapsed     map[string]bool
	sessionBranches      map[string]bool
	forest               sessionForest
	panel                string
	showRight, focusMode bool
	root                 string
	files                map[string][]workspace.Entry
	expanded             map[string]bool
	fileLoading          map[string]bool
	fileErrors           map[string]string
	fileRows             []treeNode
	sideList             listView
	rows                 []sidebarRow  // reused each frame
	sideItems            []sidebarItem // reused each frame
	sessionOrder         []int
	fileList             listView
	// fileSel is the row chosen in the file tree, by treeKey; fileForm
	// names a file or folder to make or rename.
	fileSel  string
	fileForm fileForm
	// fsearch finds text in the project's files, in the file panel.
	fsearch fileSearch
	// overview shows every running agent in the center, over the
	// terminal; agentFilter narrows it to a group (0 all).
	overview         bool
	agentFilter      int
	newChat          newChatState
	groupForm        groupForm
	runningCollapsed bool
	generalCollapsed bool
	watch            *fsnotify.Watcher
	watchCancel      context.CancelFunc
	watchReady       bool
	gitCancel        context.CancelFunc
	lastRefresh      time.Time
	// worktreesChecked: when a refresh last read the project's worktrees;
	// file changes refresh often, and Git's list seldom changes.
	worktreesChecked time.Time
	git              gitrepo.Status
	gitTop           string
	graph            []gitrepo.GraphRow
	// gitRoots are the repositories the Git panels can show; gitChoice the
	// one chosen, as the list names it.
	gitRoots   []string
	gitChoice  string
	gitError   string
	graphStale bool // the history was not read with the last status
	// graphUI is the history panel's own state: the branch shown, its
	// search, a sync running, a hash copied.
	graphUI         graphUI
	gitMutation     string // an index write, commit or push in progress
	commitDrafts    map[string]*commitDraft
	commitGenerator func(context.Context, string, []string, string) (string, error)
	pushForm        *pushForm
	loading         bool
	request         uint64
	gitRequest      uint64
	previewRequest  uint64
	// docs are the files open to edit, by path; shown what showed them
	// when they were last released.
	docs  map[string]*document
	shown docsShown
	// fileTabs are the files open in tabs; popup the one over the window.
	fileTabs     []*preview
	popup        *preview
	popupLeaving *preview
	popupOpen    bool
	cardOriginID string
	cardOrigin   ui.Rect
	code         *editor.Theme
	codeFor      *ui.Theme
	// closeAnyway closes the window over unsaved edits, once asked.
	closeAnyway bool
	// sessionEnding skips dialogs when the OS has already decided to exit.
	sessionEnding bool
	// openers are the apps installed that the project can open in.
	openers  []opener
	toolForm toolForm
	// pictures are the pictures read for openers, by path; nil while read.
	pictures             map[string]ui.ImageSource
	preview              *preview
	projectForm          projectForm
	sessionForm          sessionForm
	renameOpen           bool
	renameID, renameText string
	settingsOpen         bool
	settingsSection      settingsSection
	about                aboutState
	keysOpen             bool
	confirmOpen          bool
	confirmText          string
	// A warning makes the confirmation destructive: shown under the
	// question, with its action named on a red button.
	confirmWarning, confirmLabel string
	confirmAction                func()
	message                      string
	toast                        bool // message is yet to show
	settings                     settingsForm
	shellChoicesCache            []shellChoice
	findAgentsTimer              *time.Timer
	cachedKeyBindings            []keyBinding
	frameIdx                     frameIndexes
	phone                        phoneState
	devices                      deviceState
	palette                      commandPalette
	paletteList                  listView
	// addMenu is the + button whose menu of terminal and agents is open.
	addMenu struct {
		key  string
		open bool
	}
}

func newApp(store *workspace.Store, state workspace.State) *App {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{state: state, store: store, theme: makeTheme(fontList(state.UIFont, uiFont)), ctx: ctx, cancel: cancel, updates: make(chan func(), 128), saves: make(chan workspace.State, 1), saved: make(chan struct{}), live: map[string]*liveSession{}, open: map[string]bool{}, unfolded: map[string]time.Time{}, showAll: map[string]bool{}, panel: panelFiles, showRight: true, files: map[string][]workspace.Entry{}, expanded: map[string]bool{}, fileLoading: map[string]bool{}, fileErrors: map[string]string{}, docs: map[string]*document{}, changeFolds: map[string]bool{}, pictures: map[string]ui.ImageSource{}}
	restoreCtrlC()
	a.alertDelay, a.alerting = 150*time.Millisecond, map[string]bool{}
	a.splitPercent = 50
	a.historyJobs = make(chan historyWrite, 32)
	a.historyPending = map[string][]byte{}
	a.historyVersion = map[string]uint64{}
	a.catalogRefresh = make(chan struct{}, 1)
	a.monitorTargets = make(chan []processTarget, 1)
	// Programs named by hand were the agent 自定义 before the interface
	// spoke English.
	for i := range a.state.Sessions {
		if a.state.Sessions[i].Agent == "自定义" {
			a.state.Sessions[i].Agent = agentCustom
		}
	}
	if a.state.LastAgent == "自定义" {
		a.state.LastAgent = agentCustom
	}
	// Keep new terminal records for remote history and restart; legacy tabs
	// retain their previous migration behavior.
	a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(s workspace.Session) bool {
		return s.Agent == "Shell" && s.Origin != "herdr" && s.Origin != "terminal"
	})
	started := time.Now()
	keep := map[string]bool{}
	for _, session := range a.state.Sessions {
		keep[session.ID] = true
	}
	go func() {
		// Snapshots of sessions that no longer exist, and the marker files of
		// earlier versions. Files written since launch are never touched.
		_ = store.Sweep(keep, started)
	}()
	go a.writer()
	a.pruneSearchSources()
	a.loadDevices()
	return a
}

// writer owns the disk. A workspace save waits until changes pause (at most
// saveMaxWait), so dragging a split or a burst of updates writes once.
func (a *App) writer() {
	defer close(a.saved)
	const saveDelay, saveMaxWait = 500 * time.Millisecond, 5 * time.Second
	states, histories := a.saves, a.historyJobs
	var pending *workspace.State
	var first time.Time
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	flush := func() {
		if pending == nil {
			return
		}
		if err := a.store.Save(*pending); err != nil {
			a.post(func() { a.notify(err.Error()) })
		}
		pending = nil
	}
	for states != nil || histories != nil {
		select {
		case state, ok := <-states:
			if !ok {
				states = nil
				flush()
				continue
			}
			if pending == nil {
				first = time.Now()
			}
			pending = &state
			timer.Reset(min(saveDelay, max(0, saveMaxWait-time.Since(first))))
		case <-timer.C:
			flush()
		case h, ok := <-histories:
			if !ok {
				histories = nil
				continue
			}
			var err error
			if h.Delete {
				err = a.store.DeleteHistory(h.ID)
			} else {
				err = a.store.SaveHistory(h.ID, h.Data)
			}
			a.post(func() {
				if err != nil {
					a.notify(err.Error())
					return
				}
				if a.historyVersion[h.ID] == h.Version {
					delete(a.historyPending, h.ID)
				}
			})
		}
	}
	timer.Stop()
}

// forget deletes the snapshots of sessions removed from the workspace.
func (a *App) forget(ids ...string) {
	if len(ids) > 0 {
		a.pruneSearchSources()
	}
	for _, id := range ids {
		delete(a.historyPending, id)
		a.historyVersion[id]++
		a.historyJobs <- historyWrite{ID: id, Version: a.historyVersion[id], Delete: true}
	}
}

// Run opens the workspace in data, first bringing in the data the app kept
// as AgentDesk in legacy.
func Run(data, legacy, project, smoke string) error {
	leaveAgentSession()
	// Local terminals end with the window, also when it is killed.
	procjob.Contain()
	mygo.App.SetName("Carrel")
	mygo.App.SetPath(mygo.PathUserData, data)
	hc.Session = coreSession
	if smoke == "" && !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	anchor, err := filepath.Abs(data)
	if err != nil {
		return err
	}
	data, dataWarning, err := datadir.ResolveChecked(context.Background(), anchor, checkDataMoveTerminals)
	if err != nil {
		return err
	}
	if !workspace.SamePath(data, anchor) {
		legacy = ""
	}
	mygo.App.SetPath(mygo.PathUserData, data)
	// Moved from under a running AgentDesk, its data would go on without it.
	waiting := workspace.Pending(data, legacy) && legacyRunning()
	var adoptErr error
	if !waiting {
		_, adoptErr = workspace.Adopt(data, legacy)
	}
	store, state, err := workspace.OpenStore(data)
	if err != nil {
		return err
	}
	mygo.App.SetLanguages("en", "zh-Hans")
	setUILanguage(state.Language)
	store.Anchor = anchor
	if dataWarning != "" {
		store.Warning = dataWarning
	}
	if waiting {
		store.Warning = T("Close AgentDesk, then open Carrel again to bring its projects here")
	} else if adoptErr != nil {
		store.Warning = Tf("Couldn't bring AgentDesk's projects here: %v", adoptErr)
	}
	a := newApp(store, state)
	offQuit := mygo.App.OnBeforeQuit(a.beforeQuit)
	defer offQuit()
	a.legacyKeys = legacyKeys(data, legacy)
	if project != "" {
		p, err := workspace.NormalizeProject(workspace.Project{Root: project})
		if err != nil {
			a.shutdown()
			return err
		}
		a.state.ActiveProject = a.addProject(p)
	}
	mygo.App.OnNotificationClick(func(id string) { a.post(func() { a.revealNotification(id) }) })
	go refreshShellIcon(store.Dir)
	mygo.App.OnSecondInstance(func(args []string, cwd string) {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
		if path := projectArg(args, cwd); path != "" {
			go func() {
				p, err := workspace.NormalizeProject(workspace.Project{Root: path})
				a.post(func() {
					if err != nil {
						a.notify(err.Error())
						return
					}
					a.selectProject(a.addProject(p))
				})
			}()
		}
	})
	mygo.App.WhenReady(func() {
		// The ground the first frame paints, so that opening and resizing
		// show no flash of the other theme.
		mygo.Theme.SetSource(themeSource(a.state.Theme))
		startDark := a.state.Theme == "dark" || a.state.Theme == "" && mygo.Theme.IsDark()
		startVibrancy := backdropVibrancy(a.state.Backdrop)
		initVibrancy := startVibrancy
		if runtime.GOOS == "windows" && initVibrancy == mygo.VibrancyNone {
			// WS_EX_NOREDIRECTIONBITMAP is immutable after window creation on Windows.
			// Initialize with a material and immediately switch off so runtime toggling works.
			initVibrancy = mygo.VibrancyTabbed
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Carrel", Width: 1440, Height: 900, MinWidth: 1000, MinHeight: 640, TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: titleBarHeight, BackgroundColor: "light-dark(#e8e8ec, #09090b)", Vibrancy: initVibrancy, StateKey: "workspace", Content: ui.View(a.view)})
		if initVibrancy != startVibrancy {
			a.win.SetVibrancy(startVibrancy)
		}
		a.lastBackdrop, a.backdropSet = startVibrancy, true
		a.syncAppIcon(startDark)
		a.win.OnClose(a.beforeClose)
		a.win.OnClosed(a.shutdown)
		a.focused = a.win.IsFocused()
		a.alertFn = a.showAlert
		a.win.OnBlur(func() { a.post(func() { a.focused = false }) })
		if smoke != "" {
			a.discoveryRoots = &agents.Roots{Codex: filepath.Join(a.store.Dir, "fixture-codex"), Claude: filepath.Join(a.store.Dir, "fixture-claude")}
		}
		if store.Warning != "" {
			a.notify(store.Warning)
		}
		a.noticeRecovery()
		a.startDiscovery()
		a.findAgents()
		a.findOpeners()
		go sweepPastes(time.Now())
		if smoke == "" {
			a.startCore()
			if a.state.Phone.On {
				a.startPhone()
			}
		}
		a.win.OnFocus(func() {
			a.post(func() {
				a.focused = true
				a.markSeen()
				if time.Since(a.lastRefresh) > 2*time.Second {
					a.findAgents()
					a.findOpeners()
					a.refresh()
					a.refreshCatalog()
					a.rediscoverWorktrees("")
				}
			})
		})
		if a.state.Project(a.state.ActiveProject) == nil && len(a.state.Projects) > 0 {
			a.state.ActiveProject = a.state.Projects[0].ID
		}
		if a.state.ActiveProject != "" {
			a.selectProject(a.state.ActiveProject)
		}
		if smoke != "" {
			a.startSmoke(smoke)
		}
	})
	err = mygo.App.Run()
	a.shutdown()
	return err
}

// addProject adds p unless a project already has its main folder, and
// returns the project's ID.
func (a *App) addProject(p workspace.Project) string {
	for _, item := range a.state.Projects {
		if workspace.SamePath(item.Root, p.Root) {
			return item.ID
		}
	}
	a.state.Projects = append(a.state.Projects, p)
	a.save()
	return p.ID
}

// projectArg finds --project in another launch's arguments, relative to the
// folder it was launched from.
func projectArg(args []string, cwd string) string {
	for i, arg := range args {
		value, ok := "", false
		for _, flag := range []string{"--project", "-project"} {
			if arg == flag && i+1 < len(args) {
				value, ok = args[i+1], true
			} else if v, cut := strings.CutPrefix(arg, flag+"="); cut {
				value, ok = v, true
			}
		}
		if ok && value != "" {
			if !filepath.IsAbs(value) && cwd != "" {
				value = filepath.Join(cwd, value)
			}
			return value
		}
	}
	return ""
}

func (a *App) post(fn func()) {
	if a.closing.Load() {
		return
	}
	select {
	case a.updates <- fn:
		// Painting pauses while a native window is minimized or occluded.
		// Drain on the main event loop too, so alerts, phone input and worker
		// acknowledgements keep flowing. Coalesce dispatches, never block a
		// worker on the UI thread during shutdown.
		if c := a.uiContext.Load(); c != nil && a.updateScheduled.CompareAndSwap(false, true) {
			c.Post(func() {
				a.updateScheduled.Store(false)
				if !a.closing.Load() {
					a.drain()
				}
			})
		}
	case <-a.ctx.Done():
	}
}
func (a *App) drain() {
	if a.drainUpdates() {
		if a.uiModel != nil {
			a.uiModel.publish()
			return
		}
		a.syncTaskTracking()
		a.syncAgentActivities()
		a.syncPhone()
	}
}

// prepareView publishes a complete model snapshot after an input or worker
// event. It runs on the UI thread even when the window is not being painted.
func (a *App) prepareView() {
	a.rebuildFrameIndexes()
	defer a.clearFrameIndexes()
	a.syncChatViews()
	a.syncDeviceConversation()
	a.syncSearch()
	if p := a.currentProject(); p != nil && a.panel == panelFiles && a.showRight {
		a.syncFileSearch(p.Roots())
	}
	a.releaseDocuments()
	a.syncTaskTracking()
	a.taskGroups()
	a.markSeen()
	a.syncAgentActivities()
	a.followTheme()
	a.syncPhone()
	a.autoSave()
	if a.uiModel != nil {
		c := a.uiModel.context
		c.SetTheme(a.theme)
		if a.toast {
			a.toast = false
			c.Toast(a.message)
		}
	}
}

// Drain queued worker results on the native event loop, including while
// painting is paused. The caller publishes once after the batch.
func (a *App) drainUpdates() bool {
	updated := false
	for {
		select {
		case fn := <-a.updates:
			fn()
			updated = true
		default:
			return updated
		}
	}
}
func (a *App) save() {
	a.syncLabels()
	s := a.state
	s.Projects = slices.Clone(s.Projects)
	s.Worktrees = slices.Clone(s.Worktrees)
	s.Tasks = slices.Clone(s.Tasks)
	s.Sessions = slices.Clone(s.Sessions)
	s.Removed = maps.Clone(s.Removed)
	s.AgentCommands = maps.Clone(s.AgentCommands)
	s.GitRepos = maps.Clone(s.GitRepos)
	if l := a.live[s.ActiveSession]; l != nil && !l.History {
		s.ActiveSession = l.SessionID
	} else if s.Session(s.ActiveSession) == nil {
		s.ActiveSession = ""
	}
	select {
	case a.saves <- s:
	default:
		select {
		case <-a.saves:
		default:
		}
		a.saves <- s
	}
}
func (a *App) notify(text string) { a.message, a.toast = text, true }

func (a *App) shutdown() {
	if a.closing.Swap(true) {
		return
	}
	a.cancel()
	a.stopDevice()
	a.devices.workers.Wait()
	shutdownNotifications()
	tunnelDone := a.phone.tunnelDone
	a.stopPhoneTunnel()
	if tunnelDone != nil {
		select {
		case <-tunnelDone:
		case <-time.After(4 * time.Second):
		}
	}
	if a.searchIndex != nil {
		_ = a.searchIndex.Close()
	}
	if a.phone.srv != nil {
		a.phone.srv.Stop()
	}
	if a.watch != nil {
		_ = a.watch.Close()
	}
	local := a.ending
	for id, l := range a.live {
		if !l.History {
			a.snapshotTerminal(id, l)
		}
		_ = l.Term.Close()
		if l.Conn == nil && !l.History {
			local = append(local, l.Term)
		}
	}
	// Local programs end with the app; core terminals were only detached.
	deadline := time.After(2 * time.Second)
waitTerminals:
	for _, t := range local {
		select {
		case <-t.Done():
		case <-deadline:
			break waitTerminals
		}
	}
	a.save()
	close(a.saves)
	close(a.historyJobs)
	<-a.saved
}

func (a *App) selectProject(id string) {
	a.hideUsage()
	a.tasks.Open = false
	p := a.state.Project(id)
	if p == nil {
		return
	}
	next := checkoutKey{id, p.Worktree}
	changed := a.viewCheckout != next
	previous := a.viewCheckout
	savedView, hasView := a.checkoutViews[next]
	file := a.preview
	if changed {
		a.rememberCheckoutView()
		file = savedView.File
	}
	a.state.ActiveProject = id
	a.viewCheckout = next
	if changed {
		if hasView || previous.project != "" {
			a.state.ActiveSession = savedView.Session
		}
		a.splitID = savedView.Split
	}
	a.setWorktreeProject()
	a.discoverWorktrees(*p)
	p = a.currentProject()
	if !a.open[id] {
		a.unfold(id)
	}
	if s := a.terminalInfo(a.state.ActiveSession); s == nil || s.ProjectID != id || !a.inCurrentWorktree(*s) {
		a.state.ActiveSession = ""
		if !hasView || savedView.Session != "" {
			for _, t := range a.terminals {
				if t.ProjectID == id && a.inCurrentWorktree(t) {
					a.state.ActiveSession = t.ID
					break
				}
			}
			for _, s := range a.state.ProjectSessions(id) {
				if a.state.ActiveSession == "" && a.inCurrentWorktree(s) {
					a.state.ActiveSession = s.ID
					break
				}
			}
		}
	}
	// The repository chosen last in this checkout, which loadGit checks
	// is still one of the project's.
	a.root = cmp.Or(a.state.GitRepos[workspace.CheckoutKey(id, p.Worktree)], p.Root)
	a.gitTop = ""
	a.git = gitrepo.Status{}
	a.graph = nil
	a.gitRoots = nil
	a.commit = nil
	a.files = map[string][]workspace.Entry{}
	a.resetWatch(*p)
	a.overview = false
	a.newChat.Open = false
	a.preview = nil
	if file != nil && slices.Contains(a.fileTabs, file) {
		a.preview = file
	}
	a.previewRequest++
	a.refresh()
	if a.state.ActiveSession != "" {
		a.restoreHistory(a.state.ActiveSession)
	}
	a.save()
}

func (a *App) refreshCatalog() {
	select {
	case a.catalogRefresh <- struct{}{}:
	default:
	}
}

func (a *App) refresh() {
	a.refreshProjectBranches()
	p := a.currentProject()
	if p == nil {
		return
	}
	a.lastRefresh = time.Now()
	a.rediscoverWorktrees(a.state.ActiveProject)
	a.checkDocuments()
	a.request++
	a.loading = true
	a.gitError = ""
	a.fileLoading = map[string]bool{}
	a.fileErrors = map[string]string{}
	// The main folder shows its files at first, the extra ones folded.
	for _, r := range p.Roots() {
		k := treeKey(r, "")
		if _, set := a.expanded[k]; !set {
			a.expanded[k] = r == p.Root
		}
		if a.expanded[k] {
			a.loadDir(*p, r, "")
		}
	}
	a.rebuildTree()
	a.loadGit()
}

func (a *App) loadGit() {
	if a.changeScope == "session" || a.panel == panelChanges && a.showRight {
		a.loadSessionChanges()
	}
	a.gitRequest++
	asked, req := a.root, a.gitRequest
	var roots []string
	if p := a.currentProject(); p != nil {
		roots = p.Roots()
	}
	if a.gitCancel != nil {
		a.gitCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.gitCancel = cancel
	a.loading = true
	// The history walks the whole graph (--topo-order), slow in a large
	// repository: it is read only while the graph shows, and otherwise
	// marked stale, as the watcher refreshes every 2 s under an agent.
	withGraph := a.graphShown()
	scope := a.graphUI.scope
	go func() {
		// A folder in no repository shows those right under it.
		var repos []string
		for _, r := range roots {
			repos = append(repos, gitrepo.Repositories(ctx, r)...)
		}
		root := asked
		if len(repos) > 0 && !slices.ContainsFunc(repos, func(r string) bool { return workspace.SamePath(r, asked) }) {
			root = repos[0]
		}
		status, err := gitrepo.ReadStatus(ctx, root)
		top := ""
		var graph []gitrepo.GraphRow
		var local, remote []string
		if err == nil {
			// Known before a change opens, which then starts one Git, not two.
			top, _ = gitrepo.Toplevel(ctx, root)
		}
		if err == nil && withGraph {
			// The branches the graph can show, for its picker.
			local, remote, _ = gitrepo.Branches(ctx, root)
			if scope != "" && !slices.Contains(append(fullRefs("refs/heads/", local), fullRefs("refs/remotes/", remote)...), scope) {
				scope = "" // the branch shown is gone: show them all
			}
			history, herr := gitrepo.HistoryOf(ctx, root, scope)
			if herr == nil {
				graph = gitrepo.Layout(history)
			} else if !strings.Contains(status.Branch, "No commits yet") && !strings.Contains(status.Branch, "Initial commit") {
				err = herr
			}
		}
		a.post(func() {
			if req != a.gitRequest || asked != a.root {
				return
			}
			a.root, a.gitRoots = root, repos
			a.loading = false
			a.git = status
			a.gitTop = top
			if err == nil {
				a.updateCheckoutBranch(root, status.Branch)
			}
			a.graphStale = !withGraph
			if withGraph {
				a.graph = graph
				a.graphUI.local, a.graphUI.remote = local, remote
				// A branch chosen since asks again, so this is still current.
				a.graphUI.scope = scope
			}
			if err != nil {
				a.gitError = err.Error()
			}
		})
	}()
}

// graphShown: the commit graph is on screen.
func (a *App) graphShown() bool { return a.panel == panelGraph && a.showRight && !a.focusMode }

func treeKey(root, path string) string { return root + "\x00" + path }
func (a *App) loadDir(project workspace.Project, root, path string) {
	k := treeKey(root, path)
	if a.fileLoading[k] {
		return
	}
	a.fileLoading[k] = true
	req := a.request
	go func() {
		items, err := workspace.ListFiles(project, root, path)
		a.post(func() {
			if req != a.request {
				return
			}
			delete(a.fileLoading, k)
			if err != nil {
				a.fileErrors[k] = err.Error()
			} else {
				a.files[k] = items
				if a.watch != nil {
					_ = a.watch.Add(filepath.Join(root, path))
				}
			}
			a.rebuildTree()
			for _, e := range items {
				if e.Dir && a.expanded[treeKey(root, e.Path)] {
					a.loadDir(project, root, e.Path)
				}
			}
		})
	}()
}
func (a *App) rebuildTree() {
	a.fileRows = nil
	p := a.currentProject()
	if p == nil {
		return
	}
	var walk func(string, string, int)
	walk = func(root, path string, depth int) {
		for _, e := range a.files[treeKey(root, path)] {
			a.fileRows = append(a.fileRows, treeNode{Entry: e, Root: root, Depth: depth})
			if e.Dir && a.expanded[treeKey(root, e.Path)] {
				walk(root, e.Path, depth+1)
			}
		}
	}
	for _, r := range p.Roots() {
		a.fileRows = append(a.fileRows, treeNode{Entry: workspace.Entry{Name: filepath.Base(r), Dir: true}, Root: r})
		if a.expanded[treeKey(r, "")] {
			walk(r, "", 1)
		}
	}
}
func (a *App) toggleDir(n treeNode) {
	k := treeKey(n.Root, n.Path)
	a.expanded[k] = !a.expanded[k]
	a.rebuildTree()
	if a.expanded[k] {
		if _, ok := a.files[k]; !ok {
			if p := a.currentProject(); p != nil {
				a.loadDir(*p, n.Root, n.Path)
			}
		}
	}
}

func (a *App) openFile(root, path string) {
	p := a.currentProject()
	if p == nil {
		return
	}
	project := *p
	a.previewRequest++
	req := a.previewRequest
	go func() {
		full, err := workspace.Resolve(project, root, path)
		a.post(func() {
			if req != a.previewRequest {
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			a.openDocument(full, filepath.Base(path), nil)
		})
	}()
}
func (a *App) changeIndex(ch gitrepo.Change, stage bool) {
	a.changeIndexFiles([]gitrepo.Change{ch}, stage)
}

func (a *App) editProject(id string) {
	a.projectForm = projectForm{Open: true}
	if p := a.state.Project(id); p != nil {
		a.projectForm.ID = p.ID
		a.projectForm.Name = p.Name
		a.projectForm.Root = p.Root
		a.projectForm.Extra = strings.Join(p.Extra, "\n")
		a.projectForm.GroupID = p.GroupID
	}
}
func (a *App) saveProject() {
	f := a.projectForm
	a.projectForm.Saving = true
	go func() {
		p, err := workspace.NormalizeProject(workspace.Project{ID: f.ID, Name: f.Name, Root: f.Root, Extra: strings.Split(f.Extra, "\n"), GroupID: f.GroupID})
		a.post(func() {
			a.projectForm.Saving = false
			if err != nil {
				a.projectForm.Error = err.Error()
				return
			}
			for _, other := range a.state.Projects {
				if other.ID != p.ID && workspace.SamePath(other.Root, p.Root) {
					a.projectForm.Error = T("This main folder is already in the workspace")
					return
				}
			}
			if old := a.state.Project(p.ID); old != nil {
				if workspace.SamePath(old.Root, p.Root) {
					p.Worktree = old.Worktree
				}
				*old = p
				a.checkoutGroups = nil
			} else {
				a.state.Projects = append(a.state.Projects, p)
			}
			a.projectForm.Open = false
			a.mergeCatalog()
			a.selectProject(p.ID)
			if f.TaskID != "" && a.state.Task(f.TaskID) != nil {
				a.showTasks()
				a.openTaskStart(f.TaskID)
			}
		})
	}()
}
func (a *App) pickDirectory(extra bool) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Choose a project folder"), Directory: true, Multiple: extra})
		a.post(func() {
			if err != nil {
				a.projectForm.Error = err.Error()
				return
			}
			if len(paths) == 0 {
				return
			}
			if extra {
				all := strings.TrimSpace(a.projectForm.Extra)
				if all != "" {
					all += "\n"
				}
				a.projectForm.Extra = all + strings.Join(paths, "\n")
			} else {
				a.projectForm.Root = paths[0]
				if a.projectForm.Name == "" {
					a.projectForm.Name = filepath.Base(paths[0])
				}
			}
		})
	}()
}
func (a *App) removeProject(id string) {
	a.ask(T("Remove this project and its sessions from Carrel? Its files stay."), func() {
		if a.state.ActiveProject == id {
			a.state.ActiveSession = ""
		}
		for _, terminal := range slices.Clone(a.terminals) {
			if terminal.ProjectID == id {
				a.closeTerminal(terminal.ID)
			}
		}
		for _, s := range a.state.ProjectSessions(id) {
			a.closeSession(s.ID)
			delete(a.live, s.ID)
			a.forget(s.ID)
		}
		a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(s workspace.Session) bool { return s.ProjectID == id })
		a.pruneSearchSources()
		a.fileTabs = slices.DeleteFunc(a.fileTabs, func(p *preview) bool { return p.ProjectID == id })
		a.state.Projects = slices.DeleteFunc(a.state.Projects, func(p workspace.Project) bool { return p.ID == id })
		maps.DeleteFunc(a.state.GitRepos, func(key, _ string) bool { return key == id || strings.HasPrefix(key, id+"|") })
		if a.state.ActiveProject == id {
			a.state.ActiveProject = ""
			a.state.ActiveSession = ""
			a.fileRows = nil
			a.preview = nil
			a.root = ""
			a.request++
			if a.watch != nil {
				_ = a.watch.Close()
				a.watch = nil
			}
			if len(a.state.Projects) > 0 {
				a.selectProject(a.state.Projects[0].ID)
			}
		}
		a.save()
	})
}
func (a *App) ask(text string, fn func()) {
	a.askWarning(text, "", "", fn)
}

// askWarning asks to confirm what loses something: warning says what, and
// label names the action on its button.
func (a *App) askWarning(text, warning, label string, fn func()) {
	a.confirmText = text
	a.confirmWarning, a.confirmLabel = warning, label
	a.confirmAction = fn
	a.confirmOpen = true
}

func (a *App) snapshot(id string, t *terminal.Terminal) {
	if s := a.state.Session(id); s != nil {
		s.Cols, s.Rows = t.Size()
	}
	b := t.Snapshot()
	a.historyPending[id] = b
	a.historyVersion[id]++
	a.historyJobs <- historyWrite{ID: id, Data: b, Version: a.historyVersion[id]}
}

func (a *App) statusText() string {
	if a.loading {
		return T("Reading Git…")
	}
	if a.gitError != "" {
		if notRepository(a.gitError) {
			return T("Local workspace")
		}
		return T("Git unavailable")
	}
	if a.git.Branch != "" {
		return a.git.Branch
	}
	return T("Local workspace")
}

func humanTime(t time.Time) string {
	d := time.Since(t)
	if d < time.Minute {
		return T("now")
	}
	if d < time.Hour {
		return Tf("%d min", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return Tf("%d h", int(d.Hours()))
	}
	return t.Format("01/02")
}
