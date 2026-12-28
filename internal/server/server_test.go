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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/liubang/folio.nvim/internal/protocol"
)

// ---------------------------------------------------------------------------
// Helper: create a server and return it with cleanup.
// ---------------------------------------------------------------------------

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := New(0)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	t.Cleanup(func() { srv.Shutdown() })
	return srv
}

func wsURL(srv *Server, bufnr int) string {
	return fmt.Sprintf("ws://127.0.0.1:%d/ws/?bufnr=%d", srv.Port(), bufnr)
}

func dialWS(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("Dial(%s) failed: %v", url, err)
	}
	return conn
}

// ---------------------------------------------------------------------------
// Concurrent broadcast safety under -race.
// ---------------------------------------------------------------------------

func TestBroadcast_ConcurrentSafety(t *testing.T) {
	srv := newTestServer(t)
	bufnr := 1

	const numClients = 10
	conns := make([]*websocket.Conn, numClients)
	for i := range conns {
		conns[i] = dialWS(t, wsURL(srv, bufnr))
	}
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()

	// Close half the clients immediately so writes will fail during broadcast.
	for i := 0; i < numClients/2; i++ {
		conns[i].Close()
	}
	time.Sleep(50 * time.Millisecond)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			srv.broadcast(bufnr, &protocol.OutgoingMessage{
				Type:         protocol.TypeScroll,
				Bufnr:        bufnr,
				ScrollToLine: i,
			})
		}(i)
	}
	wg.Wait()
}

// ---------------------------------------------------------------------------
// Concurrent WebSocket writes (replay + broadcast) under -race.
// ---------------------------------------------------------------------------

func TestWebSocket_ConcurrentWriteSafety(t *testing.T) {
	srv := newTestServer(t)
	bufnr := 2

	srv.hub.setLastContent(bufnr, &protocol.OutgoingMessage{
		Type: protocol.TypeRender, Bufnr: bufnr, HTML: "<p>hello</p>",
	})

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			c := dialWS(t, wsURL(srv, bufnr))
			defer c.Close()
			c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			c.ReadMessage()
		}()
		go func(n int) {
			defer wg.Done()
			srv.broadcast(bufnr, &protocol.OutgoingMessage{
				Type: protocol.TypeScroll, Bufnr: bufnr, ScrollToLine: n,
			})
		}(i)
	}
	wg.Wait()
}

// ---------------------------------------------------------------------------
// WebSocket CheckOrigin blocks Cross-Site WebSocket Hijacking (CSWSH).
// ---------------------------------------------------------------------------

func TestHandleWebSocket_CheckOrigin(t *testing.T) {
	srv := newTestServer(t)
	url := wsURL(srv, 1)

	tests := []struct {
		name      string
		origin    string
		wantAllow bool
	}{
		{"no_origin", "", true},
		{"same_127", fmt.Sprintf("http://127.0.0.1:%d", srv.Port()), true},
		{"same_localhost", fmt.Sprintf("http://localhost:%d", srv.Port()), true},
		{"evil_external", "https://evil.example.com", false},
		{"wrong_local_port", "http://127.0.0.1:9999", false},
		{"file_scheme", "file://", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hdr := http.Header{}
			if tt.origin != "" {
				hdr.Set("Origin", tt.origin)
			}
			conn, resp, err := websocket.DefaultDialer.Dial(url, hdr)
			if tt.wantAllow {
				if err != nil {
					t.Fatalf("expected origin %q to be allowed, got err: %v", tt.origin, err)
				}
				conn.Close()
			} else {
				if err == nil {
					conn.Close()
					t.Fatalf("expected origin %q to be rejected", tt.origin)
				}
				if resp == nil || resp.StatusCode != http.StatusForbidden {
					status := 0
					if resp != nil {
						status = resp.StatusCode
					}
					t.Errorf("expected 403 Forbidden for origin %q, got %d", tt.origin, status)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// parseBufnr rejects empty, non-numeric, zero, and negative buffer numbers.
// ---------------------------------------------------------------------------

func TestParseBufnr(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected int
		wantErr  bool
	}{
		{"normal_1", "1", 1, false},
		{"normal_42", "42", 42, false},
		{"invalid_alpha", "abc", 0, true},
		{"invalid_trailing", "12abc", 0, true},
		{"empty", "", 0, true},
		{"zero", "0", 0, true},
		{"negative", "-1", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseBufnr(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Errorf("parseBufnr(%q) should return an error", tt.input)
				}
				return
			}
			if err != nil {
				t.Errorf("parseBufnr(%q) unexpected error: %v", tt.input, err)
			}
			if got != tt.expected {
				t.Errorf("parseBufnr(%q) = %d, want %d", tt.input, got, tt.expected)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Path traversal via symlinks is blocked by os.OpenRoot.
// ---------------------------------------------------------------------------

func TestHandleFile_SymlinkTraversal(t *testing.T) {
	srv := newTestServer(t)

	tmpDir := t.TempDir()
	workDir := filepath.Join(tmpDir, "workdir")
	os.MkdirAll(workDir, 0755)

	externalDir := filepath.Join(tmpDir, "external")
	os.MkdirAll(externalDir, 0755)
	os.WriteFile(filepath.Join(externalDir, "secret.txt"), []byte("secret-data"), 0644)

	linkPath := filepath.Join(workDir, "link")
	if err := os.Symlink(externalDir, linkPath); err != nil {
		t.Skipf("Cannot create symlink (permissions?): %v", err)
	}

	bufnr := 10
	srv.hub.setWorkDir(bufnr, workDir)

	url := fmt.Sprintf("http://127.0.0.1:%d/files/%d/link/secret.txt", srv.Port(), bufnr)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for symlink traversal, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// Path traversal via ".." sequences is blocked.
// ---------------------------------------------------------------------------

func TestHandleFile_DotDotTraversal(t *testing.T) {
	srv := newTestServer(t)

	tmpDir := t.TempDir()
	workDir := filepath.Join(tmpDir, "project")
	os.MkdirAll(workDir, 0755)
	os.WriteFile(filepath.Join(tmpDir, "passwd"), []byte("root:x:0:0"), 0644)

	bufnr := 11
	srv.hub.setWorkDir(bufnr, workDir)

	url := fmt.Sprintf("http://127.0.0.1:%d/files/%d/..%%2fpasswd", srv.Port(), bufnr)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for .. traversal, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// Directory requests (root, ".", subdirectory) must be refused while valid
// files inside workDir are served with X-Content-Type-Options: nosniff.
// ---------------------------------------------------------------------------

func TestHandleFile_RefusesDirectoryListingAndServesValidFile(t *testing.T) {
	srv := newTestServer(t)

	workDir := t.TempDir()
	subDir := filepath.Join(workDir, "assets")
	os.MkdirAll(subDir, 0755)
	os.WriteFile(filepath.Join(subDir, "note.txt"), []byte("hello-asset"), 0644)

	bufnr := 12
	srv.hub.setWorkDir(bufnr, workDir)

	for _, rel := range []string{"", ".", "assets", "assets/"} {
		req := httptest.NewRequest("GET", fmt.Sprintf("/files/%d/%s", bufnr, rel), nil)
		w := httptest.NewRecorder()
		srv.handleFile(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("GET /files/%d/%s: expected 403 Forbidden, got %d", bufnr, rel, w.Code)
		}
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/files/%d/assets/note.txt", bufnr), nil)
	w := httptest.NewRecorder()
	srv.handleFile(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for valid file, got %d", w.Code)
	}
	if w.Body.String() != "hello-asset" {
		t.Errorf("unexpected file body: %q", w.Body.String())
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("expected X-Content-Type-Options=nosniff, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// handlePreview serves embedded frontend/index.html with 200 OK.
// ---------------------------------------------------------------------------

func TestHandlePreview_ServesEmbeddedIndexHTML(t *testing.T) {
	srv := newTestServer(t)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/preview/?bufnr=1", nil)
	srv.handlePreview(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("expected text/html Content-Type, got %q", ct)
	}
	if !strings.Contains(w.Body.String(), `id="content"`) {
		t.Errorf("expected embedded index.html content")
	}

	// Also test over real HTTP listener.
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/preview/?bufnr=1", srv.Port()))
	if err != nil {
		t.Fatalf("GET /preview/ failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected HTTP 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `id="content"`) {
		t.Errorf("expected embedded index.html from HTTP server")
	}
}

// ---------------------------------------------------------------------------
// handleContentChanged broadcasts rendered HTML and forwards Filename.
// ---------------------------------------------------------------------------

func TestHandleContentChanged_BroadcastsHTML(t *testing.T) {
	srv := newTestServer(t)
	bufnr := 1

	conn := dialWS(t, wsURL(srv, bufnr))
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)

	srv.handleContentChanged(&protocol.IncomingMessage{
		Event:      protocol.EventContentChanged,
		Bufnr:      bufnr,
		Content:    "# Hello\n\nWorld",
		CursorLine: 1,
		Filename:   "README.md",
	})

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}

	var msg protocol.OutgoingMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if msg.Type != protocol.TypeRender {
		t.Errorf("expected type=%q, got %q", protocol.TypeRender, msg.Type)
	}
	if !strings.Contains(msg.HTML, "Hello") {
		t.Errorf("expected HTML to contain 'Hello', got: %s", msg.HTML)
	}
	if msg.Filename != "README.md" {
		t.Errorf("expected filename=%q, got %q", "README.md", msg.Filename)
	}
}

// ---------------------------------------------------------------------------
// Cached lastContent replayed to late-connecting clients preserves Filename.
// ---------------------------------------------------------------------------

func TestHandleContentChanged_FilenameSurvivesReplay(t *testing.T) {
	srv := newTestServer(t)
	bufnr := 8

	srv.handleContentChanged(&protocol.IncomingMessage{
		Event:    protocol.EventContentChanged,
		Bufnr:    bufnr,
		Content:  "# Hello",
		Filename: "notes.md",
	})

	conn := dialWS(t, wsURL(srv, bufnr))
	defer conn.Close()

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}

	var msg protocol.OutgoingMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if msg.Filename != "notes.md" {
		t.Errorf("expected replayed filename=%q, got %q", "notes.md", msg.Filename)
	}
}

// ---------------------------------------------------------------------------
// handleBufferClosed releases all server-side state and closes clients with
// protocol.CloseBufferClosed (4000) so the frontend stops reconnecting.
// ---------------------------------------------------------------------------

func TestHandleBufferClosed_ReleasesStateAndSendsCloseCode4000(t *testing.T) {
	srv := newTestServer(t)
	bufnr := 42

	srv.hub.setLastContent(bufnr, &protocol.OutgoingMessage{
		Type: protocol.TypeRender, Bufnr: bufnr, HTML: "<p>x</p>",
	})
	srv.hub.setWorkDir(bufnr, t.TempDir())

	conn := dialWS(t, wsURL(srv, bufnr))
	defer conn.Close()
	// Drain the replayed initial message so the next read observes the close frame.
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("failed reading replay: %v", err)
	}

	srv.handleBufferClosed(&protocol.IncomingMessage{
		Event: protocol.EventBufferClosed,
		Bufnr: bufnr,
	})

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, err := conn.ReadMessage()
	if err == nil {
		t.Fatalf("expected WebSocket close error after buffer_closed")
	}
	closeErr, ok := err.(*websocket.CloseError)
	if !ok {
		t.Fatalf("expected *websocket.CloseError, got %T: %v", err, err)
	}
	if closeErr.Code != protocol.CloseBufferClosed {
		t.Errorf("expected close code %d, got %d", protocol.CloseBufferClosed, closeErr.Code)
	}

	srv.hub.mu.RLock()
	_, hasClients := srv.hub.clients[bufnr]
	_, hasContent := srv.hub.lastContent[bufnr]
	_, hasDir := srv.hub.workDirs[bufnr]
	srv.hub.mu.RUnlock()

	if hasClients {
		t.Errorf("expected clients[%d] to be cleared", bufnr)
	}
	if hasContent {
		t.Errorf("expected lastContent[%d] to be cleared", bufnr)
	}
	if hasDir {
		t.Errorf("expected workDirs[%d] to be cleared", bufnr)
	}
}

// ---------------------------------------------------------------------------
// unregister prunes empty bufnr buckets from hub.clients.
// ---------------------------------------------------------------------------

func TestHub_UnregisterPrunesEmptyBucket(t *testing.T) {
	hub := newBufferHub()
	entry := &connEntry{
		sendCh: make(chan []byte, 1),
		stopCh: make(chan struct{}),
		done:   make(chan struct{}),
	}
	hub.register(99, entry)
	hub.unregister(99, entry)

	hub.mu.RLock()
	_, exists := hub.clients[99]
	hub.mu.RUnlock()

	if exists {
		t.Errorf("expected empty bucket for bufnr=99 to be pruned after unregister")
	}
}
