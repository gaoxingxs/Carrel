package remote

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// PushResult describes what the provider accepted, never device delivery.
type PushResult struct {
	State     string `json:"state"`
	Code      string `json:"code,omitempty"`
	RequestID string `json:"requestId,omitempty"`
	Revision  uint64 `json:"revision,string"`
	Sequence  uint64 `json:"sequence,string"`
	At        int64  `json:"at"`
}

type PushState struct {
	T         string      `json:"t"`
	RequestID string      `json:"requestId,omitempty"`
	Epoch     string      `json:"serverEpoch"`
	Revision  string      `json:"revision"`
	Digest    string      `json:"digest"`
	Enabled   bool        `json:"enabled"`
	Code      string      `json:"code,omitempty"`
	Result    *PushResult `json:"result,omitempty"`
}

type pushTestRecord struct {
	Device string
	Until  time.Time
	Result PushResult
}

func normalizePush(sub *PushSub) (*PushSub, error) {
	if sub == nil {
		return nil, nil
	}
	x := *sub
	u, err := url.Parse(x.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || len(x.Endpoint) > 4096 {
		return nil, errors.New("bad endpoint")
	}
	k, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(x.P256dh, "="))
	if err != nil {
		return nil, errors.New("bad key")
	}
	if _, err = ecdh.P256().NewPublicKey(k); err != nil {
		return nil, errors.New("bad key")
	}
	a, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(x.Auth, "="))
	if err != nil || len(a) != 16 {
		return nil, errors.New("bad secret")
	}
	x.P256dh, x.Auth = base64.RawURLEncoding.EncodeToString(k), base64.RawURLEncoding.EncodeToString(a)
	su, err := url.Parse(x.Subject)
	if err != nil || su.Scheme != "https" || su.Host == "" || su.User != nil || len(x.Subject) > 1024 {
		x.Subject = ""
	} else {
		x.Subject = su.Scheme + "://" + su.Host
	}
	return &x, nil
}

func pushDigest(sub *PushSub, vapid string) string {
	if sub == nil {
		return ""
	}
	b, _ := json.Marshal([]string{sub.Endpoint, sub.P256dh, sub.Auth, vapid})
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Server) pushStateLocked(device string) PushState {
	v := PushState{T: "push-state", Epoch: s.epoch, Revision: "0"}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == device })
	if i < 0 {
		v.Code = "not_paired"
		return v
	}
	d := s.devices[i]
	v.Revision, v.Enabled = strconv.FormatUint(d.PushRevision, 10), d.Push != nil
	v.Digest = pushDigest(d.Push, s.vapidPublic())
	if revision, gone := s.pushGone[device]; gone && revision == d.PushRevision {
		v.Enabled, v.Digest, v.Code = false, "", "subscription_gone"
	}
	if r, ok := s.pushResults[device]; ok && r.Revision == d.PushRevision {
		v.Result = &r
	}
	return v
}

func (s *Server) publishPushState(device string) {
	s.mu.Lock()
	v := s.pushStateLocked(device)
	var peers []*peer
	for p := range s.peers {
		if p.device == device && p.supports(CapabilityPushStatus) {
			peers = append(peers, p)
		}
	}
	s.mu.Unlock()
	b, _ := json.Marshal(v)
	for _, p := range peers {
		p.push(b)
	}
	s.changed()
}

func (p *peer) pushDeviceLocked() int {
	if p.ctx.Err() != nil || p.s.srv == nil || p.epoch != p.s.epoch {
		return -1
	}
	return slices.IndexFunc(p.s.devices, func(d Device) bool { return d.ID == p.device })
}

// All device mutations share s.mu, including revocation and pairing writes.
// Publish only a fully persisted candidate, so a failed write cannot enable push.
func (p *peer) savePushLocked(sub *PushSub, expected *uint64) (bool, string) {
	s := p.s
	i := p.pushDeviceLocked()
	if i < 0 {
		return false, "not_paired"
	}
	d := s.devices[i]
	if expected != nil && *expected != d.PushRevision {
		return false, "conflict"
	}
	if d.Push == nil && sub == nil || d.Push != nil && sub != nil && *d.Push == *sub {
		if revision, gone := s.pushGone[d.ID]; gone && revision == d.PushRevision {
			return false, "subscription_gone"
		}
		return false, ""
	}
	list := slices.Clone(s.devices)
	list[i].Push, list[i].PushRevision = sub, d.PushRevision+1
	if err := saveDevices(s.dir, list); err != nil {
		return false, "save_failed"
	}
	s.devices = list
	delete(s.pushErrs, p.device)
	delete(s.pushResults, p.device)
	delete(s.pushGone, p.device)
	s.cancelDevicePushLocked(p.device)
	return true, ""
}

// subscribe preserves the original protocol without sending a test on retries.
func (p *peer) subscribe(sub *PushSub, hello Alert) error {
	sub, err := normalizePush(sub)
	if err != nil {
		return err
	}
	s := p.s
	s.mu.Lock()
	changed, code := p.savePushLocked(sub, nil)
	if changed && sub != nil {
		i := p.pushDeviceLocked()
		s.enqueuePushLocked(s.devices[i], Alert{Title: hello.Title, Body: hello.Body}, "")
	}
	s.mu.Unlock()
	if changed {
		s.publishPushState(p.device)
	}
	if code != "" {
		return errors.New(code)
	}
	return nil
}

func (p *peer) handlePush(r request) {
	if !p.supports(CapabilityPushStatus) {
		if r.T == "push" && r.RequestID == "" && r.PushRevision == nil {
			if err := p.subscribe(r.Sub, r.Hello); err != nil {
				p.deliver(p.ctx, map[string]string{"t": "error", "error": err.Error()})
			}
		} else {
			p.deliver(p.ctx, map[string]string{"t": "error", "code": "unsupported_capability"})
		}
		return
	}
	s := p.s
	var sub *PushSub
	var err error
	if r.T == "push" {
		sub, err = normalizePush(r.Sub)
	}
	s.mu.Lock()
	code := ""
	changed := false
	i := p.pushDeviceLocked()
	if i < 0 {
		code = "not_paired"
	} else if r.RequestID == "" || len(r.RequestID) > 128 || len(r.TestID) > 128 {
		code = "bad_request"
	} else if err != nil {
		code = "invalid_subscription"
	} else {
		switch r.T {
		case "push":
			if r.PushRevision == nil {
				code = "bad_request"
			} else {
				changed, code = p.savePushLocked(sub, r.PushRevision)
			}
		case "push-test":
			code = s.testPushLocked(s.devices[i], r)
		}
	}
	v := s.pushStateLocked(p.device)
	v.RequestID = r.RequestID
	if code != "" {
		v.Code = code
	}
	if r.TestID != "" {
		if rec, ok := s.pushTests[p.device+":"+r.TestID]; ok && s.now().Before(rec.Until) && strconv.FormatUint(rec.Result.Revision, 10) == v.Revision {
			v.Result = &rec.Result
		} else {
			v.Result = &PushResult{State: "unknown", RequestID: r.TestID}
		}
	}
	s.mu.Unlock()
	p.deliver(p.ctx, v)
	if changed {
		s.publishPushState(p.device)
	}
}

func (s *Server) testPushLocked(d Device, r request) string {
	now := s.now()
	for key, rec := range s.pushTests {
		if !now.Before(rec.Until) {
			delete(s.pushTests, key)
		}
	}
	key := d.ID + ":" + r.RequestID
	if rec, ok := s.pushTests[key]; ok {
		if rec.Result.Revision != d.PushRevision {
			return "conflict"
		}
		s.pushResults[d.ID] = rec.Result
		return ""
	}
	if r.PushRevision == nil || *r.PushRevision != d.PushRevision {
		return "conflict"
	}
	if d.Push == nil {
		return "not_subscribed"
	}
	if revision, gone := s.pushGone[d.ID]; gone && revision == d.PushRevision {
		return "subscription_gone"
	}
	if now.Sub(s.pushLastTest[d.ID]) < 10*time.Second {
		return "rate_limited"
	}
	if len(s.pushTests) >= 64 {
		return "test_capacity"
	}
	s.pushLastTest[d.ID] = now
	body := "Carrel test notification"
	if s.info.Lang == "zh" {
		body = "Carrel 测试通知"
	}
	s.enqueuePushLocked(d, Alert{Title: s.info.Name, Body: body}, r.RequestID)
	return ""
}

// PushError is a safe diagnostic for the native device list.
func (s *Server) PushError(id string) string { s.mu.Lock(); defer s.mu.Unlock(); return s.pushErrs[id] }
