// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package http

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ai-cs-chatbot/internal/service/chat"
	"golang.org/x/time/rate"
)

type ChatService interface {
	EnsureConversation(context.Context, string, []byte) error
	ProcessMessage(context.Context, string, string, string, string, func(string) error) (bool, error)
	History(context.Context, string, []byte) (string, []chat.Message, error)
}

type ChatRequest struct {
	ConversationID string `json:"conversation_id"`
	Message        string `json:"message"`
}

type StreamEventChunk struct {
	Chunk string `json:"chunk"`
}

type StreamEventDone struct {
	Done       bool `json:"done"`
	NeedsHuman bool `json:"needs_human"`
}

type IPRateLimiter struct {
	ips         map[string]ipLimiterEntry
	mu          sync.Mutex
	r           rate.Limit
	b           int
	lastCleanup time.Time
}

type ipLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

const (
	maxIPLimiterEntries = 10000
	ipLimiterTTL        = 10 * time.Minute
	ipLimiterCleanup    = time.Minute
)

func NewIPRateLimiter(r rate.Limit, b int) *IPRateLimiter {
	return &IPRateLimiter{
		ips: make(map[string]ipLimiterEntry),
		r:   r,
		b:   b,
	}
}

func (i *IPRateLimiter) GetLimiter(ip string) *rate.Limiter {
	now := time.Now()
	i.mu.Lock()
	defer i.mu.Unlock()

	if now.Sub(i.lastCleanup) >= ipLimiterCleanup {
		for knownIP, entry := range i.ips {
			if now.Sub(entry.lastSeen) >= ipLimiterTTL {
				delete(i.ips, knownIP)
			}
		}
		i.lastCleanup = now
	}

	if entry, exists := i.ips[ip]; exists {
		entry.lastSeen = now
		i.ips[ip] = entry
		return entry.limiter
	}

	if len(i.ips) >= maxIPLimiterEntries {
		oldestIP := ""
		var oldest time.Time
		for knownIP, entry := range i.ips {
			if oldestIP == "" || entry.lastSeen.Before(oldest) {
				oldestIP, oldest = knownIP, entry.lastSeen
			}
		}
		delete(i.ips, oldestIP)
	}

	limiter := rate.NewLimiter(i.r, i.b)
	i.ips[ip] = ipLimiterEntry{limiter: limiter, lastSeen: now}
	return limiter
}

type ChatHandler struct {
	orchestrator   ChatService
	limiter        *IPRateLimiter
	trustedProxies []netip.Prefix
	brandName      string
	adminContact   string
}

func NewChatHandler(o ChatService, brand string, contact string, trustedProxies ...netip.Prefix) *ChatHandler {
	return &ChatHandler{
		orchestrator: o,
		// Rate limit: 5 requests per minute, with a burst capacity of 3.
		limiter:        NewIPRateLimiter(rate.Every(12*time.Second), 3),
		trustedProxies: trustedProxies,
		brandName:      brand,
		adminContact:   contact,
	}
}

func (h *ChatHandler) clientIP(r *http.Request) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	remote, err := netip.ParseAddr(remoteHost)
	if err != nil {
		return r.RemoteAddr
	}
	remote = remote.Unmap()
	if !isTrustedProxy(remote, h.trustedProxies) {
		return remote.String()
	}

	forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if len(forwarded) == 1 && strings.TrimSpace(forwarded[0]) == "" {
		return remote.String()
	}
	current := remote
	for idx := len(forwarded) - 1; idx >= 0; idx-- {
		candidate, err := netip.ParseAddr(strings.TrimSpace(forwarded[idx]))
		if err != nil {
			return remote.String()
		}
		current = candidate.Unmap()
		if !isTrustedProxy(current, h.trustedProxies) {
			return current.String()
		}
	}
	return current.String()
}

func isTrustedProxy(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func accessTokenHash(r *http.Request) ([]byte, bool) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return nil, false
	}
	token, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(token) != 32 {
		return nil, false
	}
	hash := sha256.Sum256(token)
	return hash[:], true
}

func (h *ChatHandler) HandleStreamChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Metode tidak diizinkan", http.StatusMethodNotAllowed)
		return
	}

	// 1. Extract the client IP and apply rate limiting.
	ip := h.clientIP(r)

	if !h.limiter.GetLimiter(ip).Allow() {
		http.Error(w, "Terlalu banyak permintaan (Rate limit exceeded)", http.StatusTooManyRequests)
		return
	}

	// 2. Decode the request body.
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" ||
		utf8.RuneCountInString(req.Message) > 2000 || !uuidRe.MatchString(req.ConversationID) {
		http.Error(w, "Payload tidak valid atau format salah", http.StatusBadRequest)
		return
	}

	tokenHash, ok := accessTokenHash(r)
	if !ok {
		http.Error(w, "Token sesi tidak valid", http.StatusUnauthorized)
		return
	}
	if err := h.orchestrator.EnsureConversation(r.Context(), req.ConversationID, tokenHash); err != nil {
		if errors.Is(err, chat.ErrConversationAccessDenied) {
			http.Error(w, "Percakapan tidak ditemukan", http.StatusNotFound)
			return
		}
		log.Printf("chat %s: gagal memeriksa akses sesi: %v", req.ConversationID, err)
		http.Error(w, "Internal Processing Error", http.StatusInternalServerError)
		return
	}

	// 3. Prepare the Server-Sent Events (SSE) headers.
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming tidak didukung oleh browser/koneksi Anda", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// 4. Stream tokens to the HTTP response writer.
	onChunkCallback := func(chunk string) error {
		payload, err := json.Marshal(StreamEventChunk{Chunk: chunk})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", payload)
		if err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	needsHuman, err := h.orchestrator.ProcessMessage(
		r.Context(),
		req.ConversationID,
		req.Message,
		h.brandName,
		h.adminContact,
		onChunkCallback,
	)

	if err != nil {
		log.Printf("chat %s: %v", req.ConversationID, err)
		errPayload, _ := json.Marshal(map[string]string{"error": "Internal Processing Error"})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", errPayload)
		flusher.Flush()
		return
	}

	// 5. Send the closing event.
	donePayload, _ := json.Marshal(StreamEventDone{
		Done:       true,
		NeedsHuman: needsHuman,
	})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", donePayload)
	flusher.Flush()
}
