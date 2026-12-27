package webapi

import (
	"os"
	"sync"
)

const (
	messageViewCacheMaxEntries = 32
	messageViewCacheMaxBytes   = 32 << 20
)

type messageViewCacheKey struct {
	owner     string
	messageID int64
}

type messageViewCacheEntry struct {
	key      messageViewCacheKey
	identity os.FileInfo
	bytes    int64
	view     parsedMessage
}

// messageViewCache retains a bounded set of parsed messages, without attachment bodies,
// for unchanged Maildir files. Entries are isolated by mailbox owner and message ID.
type messageViewCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	bytes      int64
	entries    []messageViewCacheEntry
}

func newMessageViewCache(maxEntries int, maxBytes int64) messageViewCache {
	return messageViewCache{maxEntries: maxEntries, maxBytes: maxBytes}
}

func (c *messageViewCache) load(
	key messageViewCacheKey,
	cachedIdentity os.FileInfo,
	loader func() (parsedMessage, os.FileInfo, error),
) (parsedMessage, error) {
	if cachedIdentity != nil {
		if view, ok := c.get(key, cachedIdentity); ok {
			return view, nil
		}
	}
	view, identity, err := loader()
	if err != nil {
		return view, err
	}
	c.put(key, identity, view)
	return view, nil
}

func (c *messageViewCache) get(key messageViewCacheKey, identity os.FileInfo) (parsedMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.entries) - 1; i >= 0; i-- {
		if c.entries[i].key != key {
			continue
		}
		entry := c.entries[i]
		if !sameMessageFile(entry.identity, identity) {
			c.removeAt(i)
			return parsedMessage{}, false
		}
		if i != len(c.entries)-1 {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = entry
		}
		return entry.view, true
	}
	return parsedMessage{}, false
}

func (c *messageViewCache) put(key messageViewCacheKey, identity os.FileInfo, view parsedMessage) {
	if identity == nil || c.maxEntries <= 0 || c.maxBytes <= 0 {
		return
	}
	view = cloneParsedMessage(view)
	entryBytes := messageViewMemoryBytes(view)
	if entryBytes > c.maxBytes {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.entries {
		if c.entries[i].key == key {
			c.removeAt(i)
			break
		}
	}
	for len(c.entries) >= c.maxEntries || c.bytes+entryBytes > c.maxBytes {
		if len(c.entries) == 0 {
			break
		}
		c.removeAt(0)
	}
	c.entries = append(c.entries, messageViewCacheEntry{
		key:      key,
		identity: identity,
		bytes:    entryBytes,
		view:     view,
	})
	c.bytes += entryBytes
}

func (c *messageViewCache) removeAt(index int) {
	c.bytes -= c.entries[index].bytes
	copy(c.entries[index:], c.entries[index+1:])
	c.entries[len(c.entries)-1] = messageViewCacheEntry{}
	c.entries = c.entries[:len(c.entries)-1]
}

func sameMessageFile(cached, current os.FileInfo) bool {
	if cached == nil || current == nil {
		return false
	}
	return os.SameFile(cached, current) &&
		cached.Size() == current.Size() &&
		cached.ModTime().Equal(current.ModTime())
}

func cloneParsedMessage(view parsedMessage) parsedMessage {
	view.Attachments = append([]attachmentInfo(nil), view.Attachments...)
	return view
}

func messageViewMemoryBytes(view parsedMessage) int64 {
	size := int64(512+len(view.Attachments)*64) +
		int64(len(view.Subject)+len(view.From)+len(view.To)+len(view.Cc)+len(view.Bcc)+
			len(view.ReplyTo)+len(view.Date)+len(view.MessageID)+len(view.InReplyTo)+
			len(view.Body)+len(view.HTML)+len(view.Auth))
	for _, attachment := range view.Attachments {
		size += int64(len(attachment.Filename) + len(attachment.ContentType))
	}
	return size
}
