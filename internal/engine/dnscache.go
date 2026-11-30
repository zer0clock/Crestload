package engine

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// lookupHost resolves a hostname; injectable for tests.
var lookupHost = func(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

type dnsEntry struct {
	addrs   []string
	expires time.Time
}

// dnsCache caches DNS answers for a TTL so keep-alive heavy runs do not resolve
// the same host on every new connection.
type dnsCache struct {
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]dnsEntry
}

func newDNSCache(ttl time.Duration) *dnsCache {
	if ttl <= 0 {
		return nil
	}
	return &dnsCache{ttl: ttl, entries: map[string]dnsEntry{}}
}

// addrs returns cached or freshly resolved addresses for host.
func (c *dnsCache) addrs(ctx context.Context, host string) ([]string, error) {
	if c == nil {
		return lookupHost(ctx, host)
	}
	now := time.Now()
	c.mu.Lock()
	entry, ok := c.entries[host]
	c.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return append([]string(nil), entry.addrs...), nil
	}
	addrs, err := lookupHost(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("dns: %w", err)
	}
	c.mu.Lock()
	c.entries[host] = dnsEntry{addrs: append([]string(nil), addrs...), expires: now.Add(c.ttl)}
	c.mu.Unlock()
	return addrs, nil
}
