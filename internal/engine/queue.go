package engine

import (
	"sort"
	"sync"
	"time"
)

type qitem struct {
	device, rel string
	lastEvent   time.Time
	size, mtime int64
}

type statFn func(device, rel string) (size, mtime int64, tmp, exists bool)

// queue debounces file events: an item becomes ready once DEBOUNCE has elapsed
// since its last event, its size+mtime are unchanged since it was last
// observed, and no Syncthing temp sibling exists.
type queue struct {
	mu       sync.Mutex
	debounce time.Duration
	stat     statFn
	items    map[string]*qitem
}

func newQueue(d time.Duration, stat statFn) *queue {
	return &queue{debounce: d, stat: stat, items: map[string]*qitem{}}
}

func (q *queue) add(device, rel string) {
	size, mtime, _, _ := q.stat(device, rel)
	q.mu.Lock()
	defer q.mu.Unlock()
	k := cacheKey(device, rel)
	if it, ok := q.items[k]; ok {
		it.lastEvent, it.size, it.mtime = time.Now(), size, mtime
		return
	}
	q.items[k] = &qitem{device: device, rel: rel, lastEvent: time.Now(), size: size, mtime: mtime}
}

// Len reports queued items.
func (q *queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *queue) ready(now time.Time) []qitem {
	q.mu.Lock()
	var due []*qitem
	for _, it := range q.items {
		if now.Sub(it.lastEvent) >= q.debounce {
			due = append(due, it)
		}
	}
	q.mu.Unlock()

	var out []qitem
	for _, it := range due {
		size, mtime, tmp, exists := q.stat(it.device, it.rel)
		q.mu.Lock()
		switch {
		case tmp:
			it.lastEvent = now // Syncthing transfer in progress
		case exists && (size != it.size || mtime != it.mtime):
			it.size, it.mtime, it.lastEvent = size, mtime, now // still changing
		default:
			out = append(out, *it)
			delete(q.items, cacheKey(it.device, it.rel))
		}
		q.mu.Unlock()
	}
	sortItems(out)
	return out
}

func (q *queue) all() []qitem {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []qitem
	for k, it := range q.items {
		out = append(out, *it)
		delete(q.items, k)
	}
	sortItems(out)
	return out
}

func sortItems(out []qitem) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].device != out[j].device {
			return out[i].device < out[j].device
		}
		return out[i].rel < out[j].rel
	})
}
