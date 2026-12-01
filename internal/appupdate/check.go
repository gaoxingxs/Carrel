// Package appupdate checks public Carrel releases without downloading packages.
package appupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	RepositoryURL = "https://github.com/gaoxingxs/Carrel"
	LatestURL     = "https://api.github.com/repos/gaoxingxs/Carrel/releases/latest"
	Timeout       = 12 * time.Second
	maxResponse   = 1 << 20
)

var (
	ErrNoRelease = errors.New("no public release found")
	ErrRateLimit = errors.New("GitHub rate limit reached")
	ErrResponse  = errors.New("invalid release response")
)

type Release struct {
	Version, URL string
	Newer        bool
	Comparable   bool
}

// Check requests only the latest stable release. The caller owns the client
// and runs this off the UI thread; cancellation follows the application's life.
func Check(ctx context.Context, client *http.Client, current string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LatestURL, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Carrel-update-check")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Release{}, ErrNoRelease
	case http.StatusTooManyRequests:
		return Release{}, ErrRateLimit
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return Release{}, ErrRateLimit
		}
		fallthrough
	default:
		return Release{}, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Release{}, err
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if len(body) > maxResponse || json.Unmarshal(body, &release) != nil || release.Draft || release.Prerelease {
		return Release{}, ErrResponse
	}
	latest, ok := parseVersion(release.Tag)
	if !ok || latest.prerelease {
		return Release{}, ErrResponse
	}
	installed, known := parseVersion(current)
	r := Release{Version: strings.TrimPrefix(release.Tag, "v"), URL: RepositoryURL + "/releases/tag/" + url.PathEscape(release.Tag), Comparable: known}
	if known {
		for i := range latest.core {
			if latest.core[i] != installed.core[i] {
				r.Newer = latest.core[i] > installed.core[i]
				return r, nil
			}
		}
		r.Newer = installed.prerelease
	}
	return r, nil
}

// Match the release tags supported by the repository's release workflow.
var versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.[1-9][0-9]*)?$`)

type version struct {
	core       [3]uint64
	prerelease bool
}

func parseVersion(s string) (version, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	v := version{prerelease: m[4] != ""}
	for i := range v.core {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return version{}, false
		}
		v.core[i] = n
	}
	return v, true
}
