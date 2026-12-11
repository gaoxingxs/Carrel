package remote

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"

	webassets "carrel/web"
)

type webAsset struct {
	data, gzip []byte
	etag       string
}

// Only public embedded assets are compressed, once per process. Requests and
// encrypted session output never pass through this cache or compressor.
var phoneAssets = sync.OnceValue(func() map[string]webAsset {
	assets := make(map[string]webAsset)
	_ = fs.WalkDir(webassets.Dist, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if entry.Name() == "_headers" || entry.Name() == ".gitkeep" {
			return nil
		}
		data, err := webassets.Dist.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		a := webAsset{data: data, etag: fmt.Sprintf("%x", sum[:16])}
		if len(data) >= 1024 {
			switch path.Ext(name) {
			case ".js", ".css", ".html", ".svg", ".json":
				var buf bytes.Buffer
				zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
				_, _ = zw.Write(data)
				_ = zw.Close()
				if buf.Len() < len(data) {
					a.gzip = buf.Bytes()
				}
			}
		}
		assets[strings.TrimPrefix(name, "dist/")] = a
		return nil
	})
	return assets
})

func acceptsGzip(header string) bool {
	wildcard := false
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		coding := strings.TrimSpace(fields[0])
		if !strings.EqualFold(coding, "gzip") && coding != "*" {
			continue
		}
		quality := 1.0
		for _, parameter := range fields[1:] {
			key, value, _ := strings.Cut(strings.TrimSpace(parameter), "=")
			if strings.EqualFold(key, "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				quality = 0
				if err == nil && q > 0 && q <= 1 {
					quality = q
				}
			}
		}
		if strings.EqualFold(coding, "gzip") {
			return quality > 0
		}
		wildcard = quality > 0
	}
	return wildcard
}
