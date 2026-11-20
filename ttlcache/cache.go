package ttlcache

// cache expires entries synchronously when its logical clock advances.
// The zero value is an empty cache at time zero.
type cache struct {
	now     uint64
	entries map[string]*entry
	pending []expiration
	buggy   bool
}

type entry struct {
	value string
}

type expiration struct {
	key      string
	entry    *entry
	deadline uint64
}

// put replaces key and schedules its expiry ttl ticks from now. A zero
// ttl removes key immediately. The harness bounds now+ttl below overflow.
func (c *cache) put(key, value string, ttl uint64) {
	if ttl == 0 {
		delete(c.entries, key)
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]*entry)
	}
	e := &entry{value: value}
	c.entries[key] = e
	c.pending = append(c.pending, expiration{key, e, c.now + ttl})
}

// update refreshes a live key's value and ttl, reporting whether it existed.
func (c *cache) update(key, value string, ttl uint64) bool {
	if _, ok := c.entries[key]; !ok {
		return false
	}
	c.put(key, value, ttl)
	return true
}

func (c *cache) get(key string) (string, bool) {
	e, ok := c.entries[key]
	if !ok {
		return "", false
	}
	return e.value, true
}

func (c *cache) delete(key string) {
	delete(c.entries, key)
}

// advance moves time forward and fires every expiration due at or before now.
func (c *cache) advance(ticks uint64) {
	c.now += ticks
	pending := c.pending[:0]
	for _, event := range c.pending {
		if event.deadline > c.now {
			pending = append(pending, event)
			continue
		}
		// An old expiration must not remove a replacement entry. The
		// mutant deliberately omits this identity check.
		if c.buggy || c.entries[event.key] == event.entry {
			delete(c.entries, event.key)
		}
	}
	clear(c.pending[len(pending):])
	c.pending = pending
}
