package ttlcache

import "testing"

func TestCacheExpiry(t *testing.T) {
	for _, tt := range []struct {
		name string
		ttl  uint64
		now  uint64
		want bool
	}{
		{"zero ttl", 0, 0, false},
		{"no advance", 3, 0, true},
		{"before deadline", 3, 2, true},
		{"at deadline", 3, 3, false},
		{"after deadline", 3, 4, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var c cache
			c.put("a", "", tt.ttl)
			c.advance(tt.now)
			if value, ok := c.get("a"); value != "" || ok != tt.want {
				t.Fatalf("get at %d = (%q, %t), want (%q, %t)", tt.now, value, ok, "", tt.want)
			}
		})
	}
}

func TestCacheReplace(t *testing.T) {
	for _, tt := range []struct {
		name    string
		replace func(*testing.T, *cache)
	}{
		{"put", func(t *testing.T, c *cache) { c.put("a", "y", 3) }},
		{"update", func(t *testing.T, c *cache) {
			if !c.update("a", "y", 3) {
				t.Error("update of live key failed")
			}
		}},
		{"delete and reinsert", func(t *testing.T, c *cache) {
			c.delete("a")
			c.put("a", "y", 3)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var c cache
			c.put("a", "x", 2)
			c.advance(1)
			tt.replace(t, &c)
			c.advance(1)
			if value, ok := c.get("a"); value != "y" || !ok {
				t.Fatalf("old deadline removed replacement: got (%q, %t)", value, ok)
			}
			c.advance(2)
			if value, ok := c.get("a"); value != "" || ok {
				t.Fatalf("replacement survived its deadline: got (%q, %t)", value, ok)
			}
		})
	}
}

func TestCacheUpdate(t *testing.T) {
	for _, tt := range []struct {
		name string
		put  bool
		now  uint64
		ttl  uint64
		want bool
	}{
		{"missing", false, 0, 3, false},
		{"expired", true, 2, 3, false},
		{"live", true, 1, 3, true},
		{"zero ttl", true, 1, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var c cache
			if tt.put {
				c.put("a", "x", 2)
			}
			c.advance(tt.now)
			if got := c.update("a", "y", tt.ttl); got != tt.want {
				t.Fatalf("update = %t, want %t", got, tt.want)
			}
			wantOK := tt.want && tt.ttl > 0
			want := ""
			if wantOK {
				want = "y"
			}
			if value, ok := c.get("a"); value != want || ok != wantOK {
				t.Fatalf("get = (%q, %t), want (%q, %t)", value, ok, want, wantOK)
			}
		})
	}
}

func TestCacheExpiryOrder(t *testing.T) {
	var c cache
	c.put("a", "old", 8)
	c.put("b", "other", 4)
	c.advance(1)
	c.update("a", "short", 1) // shorter deadline comes last in the queue
	c.advance(1)
	if value, ok := c.get("a"); value != "" || ok {
		t.Fatalf("shortened expiry: got (%q, %t)", value, ok)
	}
	if value, ok := c.get("b"); value != "other" || !ok {
		t.Fatalf("unrelated key: got (%q, %t)", value, ok)
	}
	c.put("a", "new", 6) // both old and current a deadlines are 8
	c.advance(6)
	for _, key := range []string{"a", "b"} {
		if value, ok := c.get(key); value != "" || ok {
			t.Fatalf("get %q after leap: got (%q, %t)", key, value, ok)
		}
	}
	if len(c.pending) != 0 {
		t.Fatalf("%d expired events remain", len(c.pending))
	}
}
