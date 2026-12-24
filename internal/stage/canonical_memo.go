/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package stage

import (
	"bytes"
	"container/list"
	"sync"
)

// canonicalMemo is a least-recently-used map from a content digest to its
// canonical encoding, bounded by the bytes it holds. An encoding larger than an
// eighth of the bound is never kept, so one input cannot flush the rest.
type canonicalMemo struct {
	mu      sync.Mutex
	bound   int
	size    int
	order   *list.List
	entries map[[32]byte]*list.Element
}

type canonicalEntry struct {
	key   [32]byte
	value []byte
}

func newCanonicalMemo(bound int) *canonicalMemo {
	return &canonicalMemo{bound: bound, order: list.New(), entries: map[[32]byte]*list.Element{}}
}

// get returns a private copy of the encoding remembered for key.
func (m *canonicalMemo) get(key [32]byte) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	element, ok := m.entries[key]
	if !ok {
		return nil, false
	}
	m.order.MoveToFront(element)
	return bytes.Clone(element.Value.(*canonicalEntry).value), true
}

// put remembers a private copy of value under key.
func (m *canonicalMemo) put(key [32]byte, value []byte) {
	if len(value) > m.bound/8 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.entries[key]; ok {
		return
	}
	m.entries[key] = m.order.PushFront(&canonicalEntry{key: key, value: bytes.Clone(value)})
	m.size += len(value)
	for m.size > m.bound {
		oldest := m.order.Back()
		entry := m.order.Remove(oldest).(*canonicalEntry)
		delete(m.entries, entry.key)
		m.size -= len(entry.value)
	}
}
