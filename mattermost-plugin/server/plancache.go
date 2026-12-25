package main

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"sync"
)

// D72: what a request reads out of a version of a playbook (its plan, its digest, what a standing agreement is of) is a function of the
// version's text and of the copies it names by their sha256, and those never change. So the result is kept in the plugin process under a key
// made of exactly those, and a request that meets the same version again does not read its blobs or parse its plan again. Only what the
// content alone decides is kept here; whatever depends on an agreement, a standing agreement, a grant, the archive or the clock is computed
// for every request from the store.

// maxPlanCache is how many versions the process keeps the reading of; the least recently used one goes first.
const maxPlanCache = 256

type planCache struct {
	mu    sync.Mutex
	max   int
	order *list.List // front: the most recently used
	byKey map[string]*list.Element
}

type planEntry struct {
	key string
	rp  readPlan
}

func newPlanCache(max int) *planCache {
	return &planCache{max: max, order: list.New(), byKey: map[string]*list.Element{}}
}

func (c *planCache) get(key string) (readPlan, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[key]
	if !ok {
		return readPlan{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*planEntry).rp, true
}

func (c *planCache) put(key string, rp readPlan) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byKey[key]; ok {
		el.Value.(*planEntry).rp = rp
		c.order.MoveToFront(el)
		return
	}
	c.byKey[key] = c.order.PushFront(&planEntry{key, rp})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.byKey, last.Value.(*planEntry).key)
	}
}

func (c *planCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// versionKey names the content of a version: its text and each file it holds, by key, path, mode and the sha256 of the copy. Two versions
// with the same key read the same, whatever their names or numbers.
func versionKey(v Version) string {
	h := sha256.New()
	h.Write([]byte(strconv.Itoa(len(v.Text)) + ":" + v.Text))
	for _, f := range v.Files {
		x := "-"
		if f.Exec {
			x = "x"
		}
		h.Write([]byte("\n" + strconv.Itoa(len(f.Key)) + ":" + f.Key + "\t" + strconv.Itoa(len(f.Path)) + ":" + f.Path + "\t" + x + "\t" + strconv.Itoa(len(f.SHA256)) + ":" + f.SHA256))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// plans is the process's cache of what is read of versions (made on first use).
func (p *Plugin) plans() *planCache {
	p.planOnce.Do(func() { p.planCache = newPlanCache(maxPlanCache) })
	return p.planCache
}
