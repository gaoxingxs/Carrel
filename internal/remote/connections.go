package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

var ErrHostIdentityChanged = errors.New("the device identity has changed; pair it again explicitly")

// Target contains only a pinned host identity and connection metadata. ClientKey
// is a relative reference, never private key material. Targets are not local
// workspace projects, and their remote paths are never interpreted here.
type Target struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	PublicKey []byte `json:"publicKey"`
	ClientKey string `json:"clientKey"`
}

// Pairing is transient: the code is never part of a saved Target.
type Pairing struct {
	Endpoint  string
	PublicKey []byte
	Code      string
}

// NormalizeEndpoint accepts the root page served by Carrel. In particular it
// rejects credentials, query strings, and fragments, which can contain secrets.
func NormalizeEndpoint(raw string) (string, error) {
	if len(raw) > 2048 {
		return "", errors.New("device address is too long")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", errors.New("use the device's http:// or https:// address without credentials or extra paths")
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if strings.ContainsAny(host, "\\\t\r\n #?%*") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid device address")
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid device port")
		}
		port = strconv.Itoa(n)
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" && !(u.Scheme == "http" && port == "80") && !(u.Scheme == "https" && port == "443") {
		host += ":" + port
	}
	return u.Scheme + "://" + host, nil
}

func ParsePairingLink(raw string) (Pairing, error) {
	if len(raw) > 16<<10 {
		return Pairing{}, errors.New("pairing link is too long")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Pairing{}, errors.New("invalid pairing link")
	}
	fragment, err := url.ParseQuery(u.Fragment)
	if err != nil || len(fragment["k"]) != 1 || len(fragment["c"]) != 1 {
		return Pairing{}, errors.New("pairing link must include the device key and code")
	}
	key, err := base64.RawURLEncoding.DecodeString(fragment.Get("k"))
	code := fragment.Get("c")
	if err != nil || len(key) != 32 || len(code) != 6 || strings.IndexFunc(code, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return Pairing{}, errors.New("invalid pairing key or code")
	}
	if vals, ok := fragment["e"]; ok && (len(vals) != 1 || strings.TrimSpace(vals[0]) == "") {
		return Pairing{}, errors.New("invalid pairing endpoint")
	}
	rawEndpoint := fragment.Get("e")
	u.Fragment, u.RawFragment = "", ""
	baseEndpoint, err := NormalizeEndpoint(u.String())
	if err != nil {
		return Pairing{}, err
	}
	endpoint := baseEndpoint
	if rawEndpoint != "" {
		endpoint, err = NormalizeEndpoint(rawEndpoint)
		if err != nil {
			return Pairing{}, err
		}
	}
	return Pairing{Endpoint: endpoint, PublicKey: key, Code: code}, nil
}

type connectionRecord struct {
	Version int      `json:"version"`
	Targets []Target `json:"targets"`
}

// Connections is opened off the UI thread. All its methods that touch disk
// belong on a worker. No files are created simply by opening an empty store.
type Connections struct {
	mu      sync.Mutex
	dir     string
	targets []Target
}

func OpenConnections(dataDir string) (*Connections, error) {
	c := &Connections{dir: filepath.Join(dataDir, "connections")}
	data, err := readConnectionFile(filepath.Join(c.dir, "connections.json"), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	var record connectionRecord
	if err := json.Unmarshal(data, &record); err != nil || record.Version != 1 || len(record.Targets) > 128 {
		return nil, errors.New("saved device connections are damaged or use an unsupported version")
	}
	ids, endpoints := map[string]bool{}, map[string]bool{}
	for _, target := range record.Targets {
		endpoint, err := NormalizeEndpoint(target.Endpoint)
		if err != nil || endpoint != target.Endpoint || target.ID == "" || target.ID != HostIdentity(target.PublicKey) || target.ClientKey != target.ID || ids[target.ID] || endpoints[endpoint] {
			return nil, errors.New("invalid saved device connection; the original file was preserved")
		}
		ids[target.ID], endpoints[endpoint] = true, true
		c.targets = append(c.targets, target)
	}
	return c, nil
}

func (c *Connections) List() []Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.targets)
	for i := range out {
		out[i].PublicKey = slices.Clone(out[i].PublicKey)
	}
	return out
}

// PairingIdentity creates an identity before attempting a pairing, so a lost
// welcome can be recovered with the same key. A missing key of an existing
// connection is an error, not permission to silently replace its identity.
func (c *Connections) PairingIdentity(publicKey []byte) (noise.DHKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := HostIdentity(publicKey)
	if id == "" {
		return noise.DHKey{}, errors.New("invalid target public key")
	}
	key, err := c.identity(id)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	if slices.ContainsFunc(c.targets, func(t Target) bool { return t.ID == id }) {
		return noise.DHKey{}, errors.New("saved client identity is missing; pair this device again explicitly")
	}
	key, err = noise.DH25519.GenerateKeypair(nil)
	if err != nil {
		return noise.DHKey{}, err
	}
	protected, err := protectClientKey(key.Private)
	if err != nil {
		return noise.DHKey{}, err
	}
	if err := writeFile(c.keyPath(id), protected); err != nil {
		return noise.DHKey{}, err
	}
	return key, nil
}

func (c *Connections) Identity(id string) (noise.DHKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.identity(id)
}

func (c *Connections) keyPath(id string) string { return filepath.Join(c.dir, "keys", id+".key") }

func (c *Connections) identity(id string) (noise.DHKey, error) {
	decoded, err := hex.DecodeString(id)
	if err != nil || len(decoded) != 32 || strings.ToLower(id) != id {
		return noise.DHKey{}, errors.New("invalid device identity")
	}
	data, err := readConnectionFile(c.keyPath(id), 16<<10)
	if err != nil {
		return noise.DHKey{}, err
	}
	private, err := unprotectClientKey(data)
	if err != nil || len(private) != 32 {
		return noise.DHKey{}, errors.New("saved client identity cannot be read; the original file was preserved")
	}
	public, err := curve25519.X25519(private, curve25519.Basepoint)
	if err != nil {
		return noise.DHKey{}, err
	}
	return noise.DHKey{Private: private, Public: public}, nil
}

// Remember is called only after the Noise handshake authenticated verifiedKey.
// Updating an address retains the key; replacing another host at the same
// address requires explicitly forgetting that saved connection first.
func (c *Connections) Remember(target Target, verifiedKey []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(verifiedKey) != 32 || !bytes.Equal(target.PublicKey, verifiedKey) {
		return ErrHostIdentityChanged
	}
	id := HostIdentity(verifiedKey)
	if target.ID != "" && target.ID != id {
		return ErrHostIdentityChanged
	}
	endpoint, err := NormalizeEndpoint(target.Endpoint)
	if err != nil {
		return err
	}
	if _, err := c.identity(id); err != nil {
		return err
	}
	if slices.ContainsFunc(c.targets, func(t Target) bool { return t.Endpoint == endpoint && t.ID != id }) {
		return ErrHostIdentityChanged
	}
	target.ID, target.ClientKey, target.Endpoint = id, id, endpoint
	target.Name, target.PublicKey = cleanLabel(target.Name), slices.Clone(verifiedKey)
	next := slices.Clone(c.targets)
	if i := slices.IndexFunc(next, func(t Target) bool { return t.ID == id }); i >= 0 {
		next[i] = target
	} else {
		next = append(next, target)
	}
	if len(next) > 128 {
		return errors.New("too many saved devices")
	}
	return c.save(next)
}

// Forget removes local navigation only. It neither revokes this client's host
// authorization nor deletes the reusable identity of an accidentally removed
// connection. Revocation belongs to the host's paired-client controls.
func (c *Connections) Forget(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.save(slices.DeleteFunc(slices.Clone(c.targets), func(t Target) bool { return t.ID == id }))
}

func (c *Connections) save(targets []Target) error {
	data, err := json.MarshalIndent(connectionRecord{Version: 1, Targets: targets}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(c.dir, "connections.json"), data); err != nil {
		return err
	}
	c.targets = targets
	return nil
}

func readConnectionFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("saved device data is too large")
	}
	return data, nil
}
