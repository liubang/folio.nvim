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
// Created: 2026/07/02 00:09

package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/liubang/folio.nvim" // embedded frontend assets (package assets)
	"github.com/liubang/folio.nvim/internal/markdown"
	"github.com/liubang/folio.nvim/internal/protocol"

	"github.com/gorilla/websocket"
)

// Timeouts for the local-only HTTP/WebSocket sidecar. Centralized here so
// every read/write deadline in the package refers to a single source of
// truth instead of repeating literals at each call site.
const (
	wsWriteTimeout = 5 * time.Second

	httpReadHeaderTimeout = 5 * time.Second // mitigates slowloris-style stalls
	httpReadTimeout       = 10 * time.Second
	httpWriteTimeout      = 10 * time.Second
	httpIdleTimeout       = 120 * time.Second

	shutdownTimeout       = 5 * time.Second
	shutdownWriteDeadline = time.Second
)

// Server is the HTTP + WebSocket sidecar that bridges Neovim (via stdin) and
// the browser (via WebSocket). It owns the HTTP lifecycle and Markdown
// rendering; all per-buffer client/cache bookkeeping is delegated to hub.
type Server struct {
	port     int
	httpSrv  *http.Server
	upgrader websocket.Upgrader

	renderer *markdown.Renderer
	hub      *bufferHub

	shutdownOnce sync.Once
}

// New creates a Server listening on the given port (0 = auto-assign).
func New(port int) (*Server, error) {
	s := &Server{
		renderer: markdown.NewRenderer(),
		hub:      newBufferHub(),
	}
	s.upgrader = websocket.Upgrader{
		CheckOrigin: s.checkOrigin,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/preview/", s.handlePreview)
	mux.HandleFunc("/ws/", s.handleWebSocket)
	mux.HandleFunc("/files/", s.handleFile)

	// Serve embedded static assets (index.html, vendored libs) from the
	// go:embed FS so the binary is fully self-contained.
	frontendFS, err := fs.Sub(assets.Files, "frontend")
	if err != nil {
		return nil, fmt.Errorf("embed frontend: %w", err)
	}
	mux.Handle("/", http.FileServer(http.FS(frontendFS)))

	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	s.port = listener.Addr().(*net.TCPAddr).Port

	s.httpSrv = &http.Server{
		Handler: mux,
		// Conservative timeouts for local-only usage.
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
	}

	go func() {
		if err := s.httpSrv.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("folio: http serve error: %v", err)
		}
	}()

	return s, nil
}

// Port returns the TCP port the server is listening on.
func (s *Server) Port() int {
	return s.port
}

// checkOrigin guards the WebSocket endpoint against Cross-Site WebSocket
// Hijacking (CSWSH): non-browser clients (no Origin header) are allowed, while
// browser requests must originate from this exact localhost port.
func (s *Server) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	return u.Port() == strconv.Itoa(s.port)
}

// parseBufnr extracts a positive Neovim buffer number from a URL path segment
// or query string. Returns an error if the input is empty, non-numeric, or <= 0.
func parseBufnr(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty bufnr")
	}
	// strconv.Atoi rejects partial matches like "12abc" (which Sscanf would
	// silently accept), giving stricter validation.
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid bufnr %q: %w", s, err)
	}
	if n <= 0 {
		return 0, fmt.Errorf("bufnr must be positive, got %d", n)
	}
	return n, nil
}

// handlePreview serves the single-page HTML that opens a WebSocket connection
// for live preview. The HTML is read from the embedded frontend/ FS.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	data, err := assets.Files.ReadFile("frontend/index.html")
	if err != nil {
		http.Error(w, "index.html not found in embedded assets", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// handleFile serves a local file from the markdown file's directory.
// URL format: /files/{bufnr}/path/to/file.png
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/files/"), "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, "missing bufnr", http.StatusBadRequest)
		return
	}
	bufnr, err := parseBufnr(parts[0])
	if err != nil {
		http.Error(w, "invalid bufnr", http.StatusBadRequest)
		return
	}
	relPath := ""
	if len(parts) > 1 {
		relPath = parts[1]
	}
	if relPath == "" {
		// Refuse bare directory requests — otherwise directory contents would
		// be enumerated to the browser.
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	workDir := s.hub.workDir(bufnr)
	if workDir == "" {
		http.Error(w, "no work directory for buffer", http.StatusNotFound)
		return
	}

	// Confine all opens (including symlink resolution) strictly inside workDir
	// using os.OpenRoot, eliminating path traversal and TOCTOU races.
	root, err := os.OpenRoot(workDir)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	defer root.Close()

	f, err := root.Open(relPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		// Refuse directory requests (e.g. /files/1/. or /files/1/subdir/).
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// handleWebSocket upgrades an HTTP connection and registers the client for
// the given bufnr.
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Validate bufnr *before* upgrading: refusing a bad request with a plain
	// 400 is cleaner than upgrading a WebSocket only to close it immediately,
	// and avoids silently bucketing the client onto buffer 1 (which would mix
	// content and scroll events across unrelated buffers).
	bufnr, parseErr := parseBufnr(r.URL.Query().Get("bufnr"))
	if parseErr != nil {
		http.Error(w, "invalid or missing bufnr", http.StatusBadRequest)
		return
	}

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("folio: websocket upgrade error: %v", err)
		return
	}

	entry := newConnEntry(conn)
	s.hub.register(bufnr, entry)

	// Read loop — drains any client→server messages (future: click-to-scroll-back).
	go func() {
		defer func() {
			s.hub.unregister(bufnr, entry)
			entry.closeAsync(0, "")
		}()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
}

// RunStdinLoop blocks, reading JSON messages from stdin (sent by the Neovim
// Lua plugin) and broadcasting rendered HTML to connected browsers.
func (s *Server) RunStdinLoop() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024) // 64 KB initial, 10 MB max

	for scanner.Scan() {
		var msg protocol.IncomingMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			log.Printf("folio: failed to parse stdin message: %v", err)
			continue
		}

		switch msg.Event {
		case protocol.EventContentChanged:
			s.handleContentChanged(&msg)
		case protocol.EventCursorMoved:
			s.handleCursorMoved(&msg)
		case protocol.EventBufferClosed:
			s.handleBufferClosed(&msg)
		default:
			log.Printf("folio: unknown event: %s", msg.Event)
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("folio: stdin scanner error: %v", err)
	}
}

func (s *Server) handleContentChanged(msg *protocol.IncomingMessage) {
	// Store work directory for serving relative-path assets (images, etc.).
	if msg.WorkDir != "" {
		s.hub.setWorkDir(msg.Bufnr, msg.WorkDir)
	}

	html, err := s.renderer.Convert([]byte(msg.Content))
	if err != nil {
		log.Printf("folio: render error: %v", err)
		return
	}

	out := &protocol.OutgoingMessage{
		Type:         protocol.TypeRender,
		Bufnr:        msg.Bufnr,
		HTML:         string(html),
		ScrollToLine: msg.CursorLine,
		Filename:     msg.Filename,
	}
	// Cache so that late-connecting clients get content immediately.
	s.hub.setLastContent(msg.Bufnr, out)
	s.broadcast(msg.Bufnr, out)
}

func (s *Server) handleCursorMoved(msg *protocol.IncomingMessage) {
	out := protocol.OutgoingMessage{
		Type:         protocol.TypeScroll,
		Bufnr:        msg.Bufnr,
		ScrollToLine: msg.CursorLine,
	}
	s.broadcast(msg.Bufnr, &out)
}

// handleBufferClosed releases all server-side state for a buffer that Neovim
// has detached from: closes any WebSocket clients for the buffer and drops the
// cached render and the work-directory mapping. Without this, long editing
// sessions would accumulate stale entries in the hub indefinitely.
func (s *Server) handleBufferClosed(msg *protocol.IncomingMessage) {
	s.hub.release(msg.Bufnr)
}

func (s *Server) broadcast(bufnr int, msg *protocol.OutgoingMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("folio: marshal error: %v", err)
		return
	}
	s.hub.broadcast(bufnr, data)
}

// Shutdown gracefully stops the HTTP server and closes all WebSocket connections.
// Safe to call multiple times — all calls after the first are no-ops.
func (s *Server) Shutdown() {
	s.shutdownOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		s.hub.closeAll()

		if err := s.httpSrv.Shutdown(ctx); err != nil {
			log.Printf("folio: http shutdown error: %v", err)
		}
	})
}
