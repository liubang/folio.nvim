// Copyright (c) 2026 The Authors. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Authors: liubang (it.liubang@gmail.com)

package server

import (
	"encoding/json"
	"maps"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/liubang/folio.nvim/internal/protocol"
)

const clientSendBufferSize = 32

// connEntry wraps a WebSocket connection with a dedicated writer goroutine so
// that (1) gorilla/websocket's "one concurrent writer" rule is enforced without
// blocking callers, and (2) a single stalled browser tab cannot block
// RunStdinLoop or broadcasts to other buffers.
type connEntry struct {
	conn   *websocket.Conn
	sendCh chan []byte
	stopCh chan struct{}
	done   chan struct{}

	closeOnce   sync.Once
	closeMu     sync.Mutex
	closeCode   int
	closeReason string
}

func newConnEntry(conn *websocket.Conn) *connEntry {
	c := &connEntry{
		conn:   conn,
		sendCh: make(chan []byte, clientSendBufferSize),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}
	go c.writeLoop()
	return c
}

// writeLoop is the sole writer for c.conn. It drains sendCh until stopCh is
// closed or a write fails, then sends a best-effort close frame and closes the
// underlying socket.
func (c *connEntry) writeLoop() {
	defer func() {
		c.closeMu.Lock()
		code := c.closeCode
		reason := c.closeReason
		c.closeMu.Unlock()

		if code != 0 {
			_ = c.conn.SetWriteDeadline(time.Now().Add(shutdownWriteDeadline))
			_ = c.conn.WriteMessage(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(code, reason),
			)
		}
		_ = c.conn.Close()
		close(c.done)
	}()

	for {
		select {
		case <-c.stopCh:
			return
		case data := <-c.sendCh:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		}
	}
}

// enqueue schedules data to be written to the connection without blocking.
// Returns false if the connection is already closing or its send buffer is
// full (in which case the stalled connection is terminated).
func (c *connEntry) enqueue(data []byte) bool {
	select {
	case <-c.stopCh:
		return false
	case <-c.done:
		return false
	default:
	}

	select {
	case <-c.stopCh:
		return false
	case <-c.done:
		return false
	case c.sendCh <- data:
		return true
	default:
		// Slow/stalled client: drop it rather than stalling other buffers.
		c.closeAsync(websocket.CloseGoingAway, "client too slow")
		return false
	}
}

// closeAsync signals writeLoop to send a close frame (if code != 0) and close
// the connection without blocking the caller.
func (c *connEntry) closeAsync(code int, reason string) {
	c.closeOnce.Do(func() {
		c.closeMu.Lock()
		c.closeCode = code
		c.closeReason = reason
		c.closeMu.Unlock()
		close(c.stopCh)
	})
}

// close signals writeLoop to close with the given code/reason and waits for
// the close frame and socket teardown to complete.
func (c *connEntry) close(code int, reason string) {
	c.closeAsync(code, reason)
	<-c.done
}

// bufferHub owns all per-buffer server-side state: the set of connected
// WebSocket clients, the last rendered payload (replayed to late-joining
// clients), and the buffer's working directory (for resolving relative
// asset paths). Extracting this from Server keeps the HTTP/lifecycle
// concerns in server.go separate from the concurrent bookkeeping here.
type bufferHub struct {
	mu          sync.RWMutex
	clients     map[int]map[*connEntry]struct{}   // bufnr → set of connections
	lastContent map[int]*protocol.OutgoingMessage // cached last render per bufnr
	workDirs    map[int]string                    // bufnr → markdown file directory
}

func newBufferHub() *bufferHub {
	return &bufferHub{
		clients:     make(map[int]map[*connEntry]struct{}),
		lastContent: make(map[int]*protocol.OutgoingMessage),
		workDirs:    make(map[int]string),
	}
}

// register adds entry to bufnr's client set and, if a cached render exists for
// bufnr, enqueues it immediately while holding the hub lock. Because enqueue is
// non-blocking, this guarantees the replay is delivered before any subsequent
// broadcast without stalling other connections.
func (h *bufferHub) register(bufnr int, entry *connEntry) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cached, ok := h.lastContent[bufnr]; ok {
		if data, err := json.Marshal(cached); err == nil {
			entry.enqueue(data)
		}
	}

	if h.clients[bufnr] == nil {
		h.clients[bufnr] = make(map[*connEntry]struct{})
	}
	h.clients[bufnr][entry] = struct{}{}
}

// unregister removes entry from bufnr's client set and prunes the map bucket
// when no clients remain.
func (h *bufferHub) unregister(bufnr int, entry *connEntry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if entries := h.clients[bufnr]; entries != nil {
		delete(entries, entry)
		if len(entries) == 0 {
			delete(h.clients, bufnr)
		}
	}
}

// setWorkDir records the markdown file's directory for bufnr.
func (h *bufferHub) setWorkDir(bufnr int, dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.workDirs[bufnr] = dir
}

// workDir returns the recorded working directory for bufnr, or "" if none.
func (h *bufferHub) workDir(bufnr int) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.workDirs[bufnr]
}

// setLastContent caches the most recent render for bufnr so late-connecting
// clients can be brought up to date immediately.
func (h *bufferHub) setLastContent(bufnr int, msg *protocol.OutgoingMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastContent[bufnr] = msg
}

// broadcast enqueues data for every connection registered for bufnr, dropping
// (and unregistering) any connection that is closed or cannot keep up.
func (h *bufferHub) broadcast(bufnr int, data []byte) {
	h.mu.RLock()
	entries := make([]*connEntry, 0, len(h.clients[bufnr]))
	for entry := range h.clients[bufnr] {
		entries = append(entries, entry)
	}
	h.mu.RUnlock()

	var failed []*connEntry
	for _, entry := range entries {
		if !entry.enqueue(data) {
			failed = append(failed, entry)
		}
	}

	if len(failed) > 0 {
		h.mu.Lock()
		if bucket := h.clients[bufnr]; bucket != nil {
			for _, entry := range failed {
				delete(bucket, entry)
			}
			if len(bucket) == 0 {
				delete(h.clients, bufnr)
			}
		}
		h.mu.Unlock()
	}
}

// release drops all server-side state for bufnr: it closes every connected
// client with protocol.CloseBufferClosed (telling the frontend not to
// auto-reconnect) and removes the cached render and working directory.
func (h *bufferHub) release(bufnr int) {
	h.mu.Lock()
	entries := h.clients[bufnr]
	delete(h.clients, bufnr)
	delete(h.lastContent, bufnr)
	delete(h.workDirs, bufnr)
	h.mu.Unlock()

	for entry := range entries {
		entry.close(protocol.CloseBufferClosed, "buffer closed")
	}
}

// closeAll closes every connection across every buffer and clears all
// state. Used during server shutdown.
func (h *bufferHub) closeAll() {
	h.mu.Lock()
	allClients := maps.Clone(h.clients)
	h.clients = make(map[int]map[*connEntry]struct{})
	h.mu.Unlock()

	for _, entries := range allClients {
		for entry := range entries {
			entry.close(websocket.CloseGoingAway, "server shutting down")
		}
	}
}
