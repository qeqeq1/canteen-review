package cache

import (
	"sync"
	"time"
)

type item struct {
	value   any
	expires time.Time
}

// TTL 是带过期时间的并发安全内存缓存。
// 只用于「批量卡片」这类短缓存，不做持久化，进程重启即失效。
type TTL struct {
	mu    sync.RWMutex
	items map[string]item
	ttl   time.Duration
	// 允许缓存的最大条目数，超过后整体清空，避免无界增长
	max int
}

func New(ttl time.Duration, max int) *TTL {
	if max <= 0 {
		max = 512
	}
	return &TTL{
		items: make(map[string]item),
		ttl:   ttl,
		max:   max,
	}
}

func (c *TTL) Get(key string) (any, bool) {
	c.mu.RLock()
	it, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(it.expires) {
		c.mu.Lock()
		delete(c.items, key)
		c.mu.Unlock()
		return nil, false
	}
	return it.value, true
}

func (c *TTL) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= c.max {
		c.items = make(map[string]item, c.max)
	}
	c.items[key] = item{value: value, expires: time.Now().Add(c.ttl)}
}

// Delete 在数据变更后主动失效。评价写入时清掉对应窗口的批量缓存，
// 避免论坛卡片读到旧评分。
func (c *TTL) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}
