// Package remote lets a phone, or any browser, follow Carrel's agents: on
// the same network, or through a tunnel of the person's own. Everything
// past the page itself goes through a Noise connection (IK) whose key the
// pairing QR code carries in its fragment, which browsers never send: on
// plain HTTP, whoever listens on the network reads nothing, and a device
// gets in only with a pairing code once, then with its own key.
package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"carrel/internal/agentapi"

	"github.com/flynn/noise"
)

// Prologue binds the handshake to this protocol and its version.
const Prologue = "carrel-phone/1"

// DefaultPort is where the server listens unless told otherwise.
const DefaultPort = 7391

// Pairing, after Ovis: a code of six digits lives ten minutes and five
// wrong tries spend it; twenty failures in ten minutes stop pairing for ten.
const (
	codeLife   = 10 * time.Minute
	codeTries  = 5
	failWindow = 10 * time.Minute
	failLimit  = 20
	pauseFor   = 10 * time.Minute
)

var suite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

// Why a device was not let in, as the phone shows it.
const (
	errNotPaired = "not_paired"
	errCodeWrong = "code_wrong"
	errCodeOld   = "code_expired"
	errPaused    = "paused"
	errBadHello  = "bad_hello"
)

// Info is what a phone shows of the computer it reached.
type Info struct {
	Name string `json:"name"`
	Lang string `json:"lang,omitempty"`
}

// Server is phone access: the pairing state, the paired devices and the
// connections, and the web server while it runs.
type Server struct {
	dir string
	key noise.DHKey

	mu              sync.Mutex
	devices         []Device
	code            string
	codeRole        string // the role the code pairs a device in
	codeUntil       time.Time
	codeMisses      int
	fails           []time.Time
	pausedTill      time.Time
	peers           map[*peer]struct{}
	board           []byte
	boardValue      Board
	info            Info
	hosts           []string
	allowedOrigins  []string
	host            Host
	submissions     map[string]*submission
	vapid           *ecdsa.PrivateKey
	pushClient      *http.Client
	pushErrs        map[string]string // the last push that failed, by device
	pushResults     map[string]PushResult
	pushGone        map[string]uint64 // expired revisions whose removal could not be saved
	pushTests       map[string]pushTestRecord
	pushLastTest    map[string]time.Time
	pushSequence    uint64
	pushQueue       *pushDispatcher
	vapidMu         sync.Mutex
	vapidTokens     map[string]vapidToken
	srv             *http.Server
	addr            string
	epoch           string // changes on each successful Start, even on the same Server
	directory       directoryIndex
	operationCtx    context.Context
	operationCancel context.CancelFunc
	operations      map[operationKey]*operationRecord
	operationWater  map[string]uint64
	// changed is told, on a goroutine of the server, that the devices or
	// the connections changed.
	changed func()
	now     func() time.Time
}

// Open reads the key and the devices kept in dir, making the key the first
// time. Nothing listens until Start.
func Open(dir string, changed func()) (*Server, error) {
	key, err := loadKey(dir)
	if err != nil {
		return nil, err
	}
	devices, err := loadDevices(dir)
	if err != nil {
		return nil, err
	}
	vapid, err := loadVAPID(dir)
	if err != nil {
		return nil, err
	}
	if changed == nil {
		changed = func() {}
	}
	return &Server{dir: dir, key: key, devices: devices, vapid: vapid, pushClient: &http.Client{Timeout: 15 * time.Second}, pushErrs: map[string]string{}, pushGone: map[string]uint64{}, peers: map[*peer]struct{}{}, changed: changed, now: time.Now}, nil
}

// PublicKey is the key the phone checks Carrel by.
func (s *Server) PublicKey() []byte { return slices.Clone(s.key.Public) }

// SetInfo sets what phones show of this computer, as they connect.
func (s *Server) SetInfo(info Info) {
	s.mu.Lock()
	s.info = info
	s.mu.Unlock()
}

// Start listens on listen (":7391" for every address); requests only come
// in from private networks and this computer (see allowedPeer). hosts are
// names, besides addresses and this computer's, the page may be opened
// under: a tunnel's.
func (s *Server) Start(listen string, hosts []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != nil {
		s.hosts = slices.Clone(hosts)
		return nil
	}
	epoch, err := newEpoch()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	s.srv, s.addr, s.hosts = srv, ln.Addr().String(), slices.Clone(hosts)
	s.epoch = epoch
	s.operationCtx, s.operationCancel = context.WithCancel(context.Background())
	s.operations = make(map[operationKey]*operationRecord)
	s.operationWater = make(map[string]uint64)
	s.startPushLocked()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// SetHosts replaces the extra names the page may be opened under.
func (s *Server) SetHosts(hosts []string) {
	s.mu.Lock()
	s.hosts = slices.Clone(hosts)
	s.mu.Unlock()
}

// Running reports that the server listens.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv != nil
}

func (s *Server) Epoch() string { s.mu.Lock(); defer s.mu.Unlock(); return s.epoch }

// Addr is the address the server listens on, "" when stopped.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// Stop closes the server and every connection.
func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.srv
	pushQueue := s.pushQueue
	s.pushQueue = nil
	if pushQueue != nil {
		pushQueue.cancel()
	}
	s.srv, s.addr, s.epoch = nil, "", ""
	if s.operationCancel != nil {
		s.operationCancel()
	}
	peers := slices.Collect(func(yield func(*peer) bool) {
		for p := range s.peers {
			if !yield(p) {
				return
			}
		}
	})
	s.mu.Unlock()
	if pushQueue != nil {
		<-pushQueue.done
	}
	for _, p := range peers {
		p.close("stopped")
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

// Code is the pairing code, made anew when the last one was spent or ran
// out, with when it runs out.
func (s *Server) Code() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == "" || !s.now().Before(s.codeUntil) {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", time.Time{}
		}
		s.code, s.codeUntil, s.codeMisses = fmt.Sprintf("%06d", n.Int64()), s.now().Add(codeLife), 0
	}
	return s.code, s.codeUntil
}

// SetAllowedOrigins sets extra browser origins (such as a Cloudflare Pages
// hosted web shell) permitted to open a /ws WebSocket upgrade. Invalid values
// and wildcards are ignored.
func (s *Server) SetAllowedOrigins(origins []string) {
	cleaned := make([]string, 0, len(origins))
	for _, raw := range origins {
		norm, err := NormalizeEndpoint(raw)
		if err != nil {
			continue
		}
		if !slices.Contains(cleaned, norm) {
			cleaned = append(cleaned, norm)
		}
	}
	s.mu.Lock()
	s.allowedOrigins = cleaned
	s.mu.Unlock()
}

// Link is the address a phone opens to pair: base, the page's address as
// the phone reaches it, with Carrel's key and the code in its fragment.
func (s *Server) Link(base string) string {
	code, _ := s.Code()
	frag := url.Values{}
	frag.Set("k", base64.RawURLEncoding.EncodeToString(s.key.Public))
	frag.Set("c", code)
	return strings.TrimRight(base, "/") + "/#" + frag.Encode()
}

// HostedLink returns a pairing link routed through webBase (e.g. a hosted
// Cloudflare Pages web shell) with endpoint carried in the fragment (`e=`),
// falling back to s.Link(endpoint) when webBase is empty or endpoint is not HTTPS.
func (s *Server) HostedLink(webBase, endpoint string) string {
	normWeb, webErr := NormalizeEndpoint(webBase)
	normEnd, endErr := NormalizeEndpoint(endpoint)
	if webErr != nil || endErr != nil || !strings.HasPrefix(normEnd, "https://") {
		return s.Link(endpoint)
	}
	code, _ := s.Code()
	frag := url.Values{}
	frag.Set("e", normEnd)
	frag.Set("k", base64.RawURLEncoding.EncodeToString(s.key.Public))
	frag.Set("c", code)
	return normWeb + "/#" + frag.Encode()
}

// Devices are the devices paired, the first paired first.
func (s *Server) Devices() []Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.devices)
}

// Connected reports which devices are connected now, by ID.
func (s *Server) Connected() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	on := map[string]int{}
	for p := range s.peers {
		on[p.device]++
	}
	return on
}

// Remove unpairs a device and closes its connections at once.
func (s *Server) Remove(id string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return nil
	}
	s.devices = slices.Delete(slices.Clone(s.devices), i, i+1)
	s.cancelDevicePushLocked(id)
	delete(s.pushResults, id)
	delete(s.pushGone, id)
	delete(s.pushErrs, id)
	delete(s.pushLastTest, id)
	for key, test := range s.pushTests {
		if test.Device == id {
			delete(s.pushTests, key)
		}
	}
	err := saveDevices(s.dir, s.devices)
	var gone []*peer
	for p := range s.peers {
		if p.device == id {
			gone = append(gone, p)
		}
	}
	s.mu.Unlock()
	for _, p := range gone {
		p.close("removed")
	}
	go s.changed()
	return err
}

// Board is what the phones list, which they get as it changes.
type Board struct {
	Agents        []Agent       `json:"agents"`
	TerminalTheme TerminalTheme `json:"terminalTheme"`
	// Projects are where a phone starts a terminal or an agent, and Launch
	// the agents it may start: those installed.
	Projects []Project `json:"projects"`
	Launch   []string  `json:"launch"`
}

// TerminalTheme accompanies the shared terminal stream. Programs choose their
// explicit colors using the desktop's defaults, so viewers must share them.
type TerminalTheme struct {
	Foreground      string     `json:"foreground"`
	Background      string     `json:"background"`
	Cursor          string     `json:"cursor"`
	Selection       string     `json:"selection"`
	Palette         [16]string `json:"palette"`
	MinimumContrast float32    `json:"minimumContrast"`
}

// Project is one of the app's projects.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Path is its main folder, Branch the branch checked out there.
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
}

// Agent is one agent at work on the board.
type Agent struct {
	Capabilities agentapi.Capabilities `json:"capabilities"`
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	Agent        string                `json:"agent"`
	Project      string                `json:"project,omitempty"`
	ProjectID    string                `json:"projectId,omitempty"`
	// Shell: a terminal with no agent in it.
	Shell bool `json:"shell,omitempty"`
	// Group is 0 for those that need the person, 1 at work, 2 the rest.
	Group int `json:"group"`
	// State is idle, working, done, blocked, error or attention; Status
	// says it in the interface's language.
	State  string `json:"state,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
	Seen   bool   `json:"seen,omitempty"`
	// StatusID is an opaque acknowledgement token for this status change.
	StatusID string `json:"statusId,omitempty"`
	Title    string `json:"title,omitempty"`
	Since    int64  `json:"since"` // Unix milliseconds
}

// SetBoard has every phone show b, when it changed.
func (s *Server) SetBoard(b Board) {
	if b.Agents == nil {
		b.Agents = []Agent{}
	}
	if b.Projects == nil {
		b.Projects = []Project{}
	}
	if b.Launch == nil {
		b.Launch = []string{}
	}
	s.mu.Lock()
	if s.board != nil && b.TerminalTheme == s.boardValue.TerminalTheme && slices.Equal(b.Agents, s.boardValue.Agents) && slices.Equal(b.Projects, s.boardValue.Projects) && slices.Equal(b.Launch, s.boardValue.Launch) {
		s.mu.Unlock()
		return
	}
	data, err := json.Marshal(struct {
		T string `json:"t"`
		Board
	}{"board", b})
	if err != nil {
		s.mu.Unlock()
		return
	}
	// Retain values, not caller-owned backing arrays. Repeated native paints
	// can compare the snapshot without another JSON allocation/encoding.
	s.boardValue = Board{Agents: slices.Clone(b.Agents), Projects: slices.Clone(b.Projects), Launch: slices.Clone(b.Launch), TerminalTheme: b.TerminalTheme}
	s.board = data
	peers := make([]*peer, 0, len(s.peers))
	for p := range s.peers {
		peers = append(peers, p)
	}
	s.mu.Unlock()
	for _, p := range peers {
		p.push(data)
	}
}

// hello is what the phone says in the first handshake message.
type hello struct {
	V            int      `json:"v"`
	Code         string   `json:"code,omitempty"`
	Label        string   `json:"label,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// welcome is Carrel's answer in the second: the device, or why not.
type welcome struct {
	V      int    `json:"v"`
	Error  string `json:"error,omitempty"`
	Device string `json:"device,omitempty"`
	// Role is the device's: "" to answer, RoleWatch to watch only.
	Role string `json:"role,omitempty"`
	// VAPID is the key push alerts are signed with, for the page to
	// subscribe with; Push, that this device has.
	VAPID        string   `json:"vapid,omitempty"`
	Push         bool     `json:"push,omitempty"`
	HostID       string   `json:"hostId,omitempty"`
	ServerKey    string   `json:"serverKey,omitempty"`
	ServerEpoch  string   `json:"serverEpoch,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	Info
}

// admit lets in a paired device, or pairs one that brings the code.
func (s *Server) admit(key []byte, h hello, epoch string) (Device, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv == nil || epoch == "" || epoch != s.epoch {
		return Device{}, "stopped"
	}
	now := s.now()
	if i := slices.IndexFunc(s.devices, func(d Device) bool { return subtle.ConstantTimeCompare(d.Key, key) == 1 }); i >= 0 {
		s.devices = slices.Clone(s.devices)
		s.devices[i].Seen = now
		if h.Label != "" && s.devices[i].Label == "" {
			s.devices[i].Label = cleanLabel(h.Label)
		}
		_ = saveDevices(s.dir, s.devices)
		return s.devices[i], ""
	}
	if h.Code == "" {
		return Device{}, errNotPaired
	}
	if now.Before(s.pausedTill) {
		return Device{}, errPaused
	}
	if s.code == "" || !now.Before(s.codeUntil) {
		s.failed(now)
		return Device{}, errCodeOld
	}
	if subtle.ConstantTimeCompare([]byte(h.Code), []byte(s.code)) != 1 {
		if s.codeMisses++; s.codeMisses >= codeTries {
			s.code = ""
		}
		s.failed(now)
		return Device{}, errCodeWrong
	}
	// A code pairs one device.
	s.code = ""
	d := Device{ID: deviceID(key), Key: slices.Clone(key), Label: cleanLabel(h.Label), Role: s.codeRole, Added: now, Seen: now}
	s.devices = append(slices.Clone(s.devices), d)
	_ = saveDevices(s.dir, s.devices)
	return d, ""
}

// failed counts a failed pairing, pausing pairing after too many.
func (s *Server) failed(now time.Time) {
	s.fails = slices.DeleteFunc(append(s.fails, now), func(t time.Time) bool { return now.Sub(t) > failWindow })
	if len(s.fails) >= failLimit {
		s.pausedTill, s.fails, s.code = now.Add(pauseFor), nil, ""
	}
}

var errClosed = errors.New("closed")
