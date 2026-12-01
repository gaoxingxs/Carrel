package remote

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errPushPayload = errors.New("payload_too_large")

type pushOutcome struct {
	state, code string
	retry       bool
	retryAfter  time.Duration
}

func (s *Server) postPush(parent context.Context, sub *PushSub, payload []byte) pushOutcome {
	body, err := encryptPush(sub, payload, nil, nil)
	if err != nil {
		return pushOutcome{state: "failed", code: "invalid_subscription"}
	}
	if len(body) > 4096 {
		return pushOutcome{state: "failed", code: "payload_too_large"}
	}
	auth, err := s.vapidAuth(sub)
	if err != nil {
		return pushOutcome{state: "failed", code: "authentication_failed"}
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return pushOutcome{state: "failed", code: "invalid_subscription"}
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "3600")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", auth)
	resp, err := s.pushClient.Do(req)
	if err != nil {
		return pushOutcome{state: "unknown", code: "network_unknown"}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return pushOutcome{state: "accepted"}
	}
	code := "service_rejected"
	switch resp.StatusCode {
	case 404, 410:
		code = "subscription_gone"
	case 401, 403:
		code = "authentication_failed"
	case 413:
		code = "payload_too_large"
	case 429:
		code = "rate_limited"
	}
	retry := resp.StatusCode == 429 || resp.StatusCode >= 500
	delay := time.Duration(0)
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n >= 0 {
		delay = time.Duration(min(n, 86400)) * time.Second
	} else if at, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
		delay = max(0, time.Until(at))
	}
	return pushOutcome{state: "failed", code: code, retry: retry, retryAfter: delay}
}

type vapidToken struct {
	Auth    string    `json:"auth"`
	Issued  time.Time `json:"issued"`
	Expires time.Time `json:"expires"`
}

const vapidCacheFile = "vapid-tokens.json"

func (s *Server) vapidAuth(sub *PushSub) (string, error) {
	key, audience, subject := s.vapidCacheKey(sub)
	if key == "" {
		return "", errors.New("invalid_subscription")
	}
	s.vapidMu.Lock()
	defer s.vapidMu.Unlock()
	now := time.Now()
	// s.now is also used by deterministic protocol tests; protect replacement.
	s.mu.Lock()
	now = s.now()
	s.mu.Unlock()
	if s.vapidTokens == nil {
		s.vapidTokens = map[string]vapidToken{}
		if f, err := os.Open(filepath.Join(s.dir, vapidCacheFile)); err == nil {
			var saved map[string]vapidToken
			err = json.NewDecoder(io.LimitReader(f, 128<<10)).Decode(&saved)
			_ = f.Close()
			if err == nil && len(saved) <= 64 {
				for k, v := range saved {
					if strings.HasSuffix(k, "\n"+s.vapidPublic()) && len(v.Auth) < 2048 && now.Before(v.Expires) && v.Expires.Sub(v.Issued) <= 12*time.Hour && !v.Issued.After(now) {
						s.vapidTokens[k] = v
					}
				}
			}
		}
	}
	if cached, ok := s.vapidTokens[key]; ok && now.Before(cached.Expires.Add(-5*time.Minute)) {
		return cached.Auth, nil
	}
	for k, v := range s.vapidTokens {
		if !now.Before(v.Expires) {
			delete(s.vapidTokens, k)
		}
	}
	if _, ok := s.vapidTokens[key]; !ok && len(s.vapidTokens) >= 64 {
		referenced := map[string]bool{}
		s.mu.Lock()
		for _, d := range s.devices {
			if d.Push != nil {
				k, _, _ := s.vapidCacheKey(d.Push)
				referenced[k] = true
			}
		}
		s.mu.Unlock()
		for k, v := range s.vapidTokens {
			// Retain even unreferenced keys for an hour to avoid repeated JWT
			// issuance when subscriptions are removed then quickly restored.
			if !referenced[k] && !now.Before(v.Issued.Add(time.Hour)) {
				delete(s.vapidTokens, k)
				break
			}
		}
		if len(s.vapidTokens) >= 64 {
			return "", errors.New("vapid_cache_full")
		}
	}
	header := b64(`{"typ":"JWT","alg":"ES256"}`)
	expires := now.Add(12 * time.Hour)
	claims, _ := json.Marshal(map[string]any{"aud": audience, "exp": expires.Unix(), "sub": subject})
	signing := header + "." + b64(string(claims))
	digest := sha256.Sum256([]byte(signing))
	r, sg, err := ecdsa.Sign(rand.Reader, s.vapid, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sg.FillBytes(sig[32:])
	auth := "vapid t=" + signing + "." + base64.RawURLEncoding.EncodeToString(sig) + ", k=" + s.vapidPublic()
	candidate := maps.Clone(s.vapidTokens)
	candidate[key] = vapidToken{Auth: auth, Issued: now, Expires: expires}
	data, _ := json.Marshal(candidate)
	if err := writeFile(filepath.Join(s.dir, vapidCacheFile), data); err != nil {
		return "", errors.New("vapid_cache_save_failed")
	}
	s.vapidTokens = candidate
	return auth, nil
}

func (s *Server) vapidCacheKey(sub *PushSub) (key, audience, subject string) {
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", "", ""
	}
	subject = sub.Subject
	if subject == "" {
		subject = "https://localhost"
	}
	audience = u.Scheme + "://" + u.Host
	return audience + "\n" + subject + "\n" + s.vapidPublic(), audience, subject
}
