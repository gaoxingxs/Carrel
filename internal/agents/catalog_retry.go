package agents

import "os"

type unfinishedFile struct {
	agent          string
	size, modified int64
}

// ReadDirectoryChangesW can delay write notifications until a writer closes
// its file. Remember empty/partial metadata instead of relying on another event.
// Keep at most 256 candidates, stat at most 16 per tick, and read only a changed
// file. Process-owned rollouts are also discovered directly by the desktop.
func (c *Catalog) retryMetadata(path, agent string, info os.FileInfo) {
	if c.unfinished == nil {
		c.unfinished = map[string]unfinishedFile{}
	}
	if _, exists := c.unfinished[path]; !exists {
		for len(c.retryOrder) >= 256 {
			delete(c.unfinished, c.retryOrder[0])
			c.retryOrder = c.retryOrder[1:]
		}
		c.retryOrder = append(c.retryOrder, path)
	}
	c.unfinished[path] = unfinishedFile{agent, info.Size(), info.ModTime().UnixNano()}
}

func (c *Catalog) retryUnfinished() bool {
	changed := false
	for n := min(len(c.retryOrder), 16); n > 0; n-- {
		path := c.retryOrder[0]
		c.retryOrder = c.retryOrder[1:]
		previous, ok := c.unfinished[path]
		if !ok {
			continue
		}
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			delete(c.unfinished, path)
			continue
		}
		if err != nil || info.Size() == previous.size && info.ModTime().UnixNano() == previous.modified {
			c.retryOrder = append(c.retryOrder, path)
			continue
		}
		delete(c.unfinished, path)
		before := c.cache[path]
		c.read(path, previous.agent)
		changed = changed || before != c.cache[path]
	}
	return changed
}
