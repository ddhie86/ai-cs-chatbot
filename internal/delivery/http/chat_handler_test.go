// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"ai-cs-chatbot/internal/service/chat"
	"github.com/jackc/pgx/v5"
	"golang.org/x/time/rate"
)

type fakeChatService struct {
	ensureCalls   int
	processCalls  int
	chunks        []string
	needsHuman    bool
	processErr    error
	ensureErr     error
	historyCalls  int
	historyStatus string
	historyMsgs   []chat.Message
	historyErr    error
	historyHash   []byte
}

func (f *fakeChatService) EnsureConversation(context.Context, string, []byte) error {
	f.ensureCalls++
	return f.ensureErr
}

func (f *fakeChatService) ProcessMessage(_ context.Context, _, _, _, _ string, onChunk func(string) error) (bool, error) {
	f.processCalls++
	for _, chunk := range f.chunks {
		if err := onChunk(chunk); err != nil {
			return false, err
		}
	}
	return f.needsHuman, f.processErr
}

func (f *fakeChatService) History(_ context.Context, _ string, tokenHash []byte) (string, []chat.Message, error) {
	f.historyCalls++
	f.historyHash = append([]byte(nil), tokenHash...)
	return f.historyStatus, f.historyMsgs, f.historyErr
}

const testAccessToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func authorizedRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testAccessToken)
	return req
}

func TestHandleStreamChatStreamsChunksAndDone(t *testing.T) {
	service := &fakeChatService{chunks: []string{"Halo", "!"}, needsHuman: true}
	handler := NewChatHandler(service, "AutoCare", "https://example.test/contact")
	req := authorizedRequest(http.MethodPost, "/api/v1/chat/stream",
		`{"conversation_id":"b7b2c130-91c0-4dc9-b5ed-675a8369b95d","message":"halo"}`,
	)
	req.RemoteAddr = "192.0.2.1:1234"
	recorder := httptest.NewRecorder()

	handler.HandleStreamChat(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("got Content-Type %q, want text/event-stream", got)
	}
	for _, event := range []string{
		`data: {"chunk":"Halo"}`,
		`data: {"chunk":"!"}`,
		`data: {"done":true,"needs_human":true}`,
	} {
		if !strings.Contains(recorder.Body.String(), event) {
			t.Errorf("stream response missing %q:\n%s", event, recorder.Body.String())
		}
	}
	if service.processCalls != 1 {
		t.Fatalf("ProcessMessage called %d times, want 1", service.processCalls)
	}
	if service.ensureCalls != 1 {
		t.Fatalf("EnsureConversation called %d times, want 1", service.ensureCalls)
	}
}

func TestHandleStreamChatRejectsInvalidRequestBeforeProcessing(t *testing.T) {
	service := &fakeChatService{}
	handler := NewChatHandler(service, "AutoCare", "https://example.test/contact")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/stream", strings.NewReader(
		`{"conversation_id":"not-a-uuid","message":"hello"}`,
	))
	recorder := httptest.NewRecorder()

	handler.HandleStreamChat(recorder, req)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	if service.processCalls != 0 {
		t.Fatalf("ProcessMessage called %d times for invalid request, want 0", service.processCalls)
	}
}

func TestHandleStreamChatRequiresAccessToken(t *testing.T) {
	service := &fakeChatService{}
	handler := NewChatHandler(service, "AutoCare", "https://example.test/contact")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/stream", strings.NewReader(
		`{"conversation_id":"b7b2c130-91c0-4dc9-b5ed-675a8369b95d","message":"hello"}`,
	))
	recorder := httptest.NewRecorder()

	handler.HandleStreamChat(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if service.ensureCalls != 0 || service.processCalls != 0 {
		t.Fatal("unauthenticated request reached the chat service")
	}
}

func TestHandleHistoryRequiresConversationToken(t *testing.T) {
	service := &fakeChatService{}
	handler := NewChatHandler(service, "AutoCare", "")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chat/history/b7b2c130-91c0-4dc9-b5ed-675a8369b95d", nil)
	req.SetPathValue("conversation_id", "b7b2c130-91c0-4dc9-b5ed-675a8369b95d")
	recorder := httptest.NewRecorder()

	handler.HandleHistory(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if service.historyCalls != 0 {
		t.Fatalf("History called %d times without a token, want 0", service.historyCalls)
	}
}

func TestHandleHistoryUsesTokenAndReturnsMessages(t *testing.T) {
	service := &fakeChatService{
		historyStatus: "escalated",
		historyMsgs: []chat.Message{{
			ID:        9,
			Role:      "model",
			Content:   "Silakan hubungi CS.",
			Escalated: true,
		}},
	}
	handler := NewChatHandler(service, "AutoCare", "")
	req := authorizedRequest(http.MethodGet, "/api/v1/chat/history/b7b2c130-91c0-4dc9-b5ed-675a8369b95d", "")
	req.SetPathValue("conversation_id", "b7b2c130-91c0-4dc9-b5ed-675a8369b95d")
	recorder := httptest.NewRecorder()

	handler.HandleHistory(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var response struct {
		Status   string         `json:"status"`
		Messages []chat.Message `json:"messages"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode history response: %v", err)
	}
	if response.Status != "escalated" || len(response.Messages) != 1 || response.Messages[0].ID != 9 {
		t.Fatalf("unexpected history response: %+v", response)
	}
	tokenHash := sha256.Sum256(make([]byte, 32))
	if !bytes.Equal(service.historyHash, tokenHash[:]) {
		t.Fatal("History was not scoped to the hashed bearer token")
	}
}

func TestHandleHistoryDoesNotRevealUnauthorizedConversation(t *testing.T) {
	service := &fakeChatService{historyErr: pgx.ErrNoRows}
	handler := NewChatHandler(service, "AutoCare", "")
	req := authorizedRequest(http.MethodGet, "/api/v1/chat/history/b7b2c130-91c0-4dc9-b5ed-675a8369b95d", "")
	req.SetPathValue("conversation_id", "b7b2c130-91c0-4dc9-b5ed-675a8369b95d")
	recorder := httptest.NewRecorder()

	handler.HandleHistory(recorder, req)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestHandleStreamChatEnforcesRateLimit(t *testing.T) {
	service := &fakeChatService{}
	handler := NewChatHandler(service, "AutoCare", "https://example.test/contact")
	handler.limiter = NewIPRateLimiter(rate.Every(time.Minute), 1)

	request := func() *httptest.ResponseRecorder {
		req := authorizedRequest(http.MethodPost, "/api/v1/chat/stream",
			`{"conversation_id":"b7b2c130-91c0-4dc9-b5ed-675a8369b95d","message":"hello"}`,
		)
		req.RemoteAddr = "192.0.2.2:1234"
		recorder := httptest.NewRecorder()
		handler.HandleStreamChat(recorder, req)
		return recorder
	}

	if got := request().Code; got != http.StatusOK {
		t.Fatalf("first request got status %d, want %d", got, http.StatusOK)
	}
	if got := request().Code; got != http.StatusTooManyRequests {
		t.Fatalf("second request got status %d, want %d", got, http.StatusTooManyRequests)
	}
	if service.processCalls != 1 {
		t.Fatalf("ProcessMessage called %d times, want 1", service.processCalls)
	}
}

func TestIPRateLimiterEnforcement(t *testing.T) {
	limiter := NewIPRateLimiter(rate.Every(100*time.Millisecond), 2)
	ipLimiter := limiter.GetLimiter("192.0.2.3")

	if !ipLimiter.Allow() || !ipLimiter.Allow() {
		t.Fatal("first two requests should be allowed by burst capacity")
	}
	if ipLimiter.Allow() {
		t.Fatal("third request should be rejected before a token is replenished")
	}
	time.Sleep(120 * time.Millisecond)
	if !ipLimiter.Allow() {
		t.Fatal("request should be allowed after a token is replenished")
	}
}

func TestIPRateLimiterStaysBounded(t *testing.T) {
	limiter := NewIPRateLimiter(rate.Every(time.Minute), 1)
	for idx := 0; idx <= maxIPLimiterEntries; idx++ {
		limiter.GetLimiter(fmt.Sprintf("192.0.2.%d", idx))
	}
	if got := len(limiter.ips); got > maxIPLimiterEntries {
		t.Fatalf("stored %d limiters, maximum is %d", got, maxIPLimiterEntries)
	}
}

func TestIPRateLimiterExpiresInactiveEntries(t *testing.T) {
	limiter := NewIPRateLimiter(rate.Every(time.Minute), 1)
	limiter.GetLimiter("stale")
	limiter.mu.Lock()
	entry := limiter.ips["stale"]
	entry.lastSeen = time.Now().Add(-ipLimiterTTL - time.Second)
	limiter.ips["stale"] = entry
	limiter.lastCleanup = time.Now().Add(-ipLimiterCleanup - time.Second)
	limiter.mu.Unlock()

	limiter.GetLimiter("fresh")

	if _, exists := limiter.ips["stale"]; exists {
		t.Fatal("inactive limiter entry was not expired")
	}
}

func TestClientIPTrustsForwardedHeaderOnlyFromConfiguredProxy(t *testing.T) {
	proxyPrefix := netip.MustParsePrefix("192.0.2.0/24")
	handler := NewChatHandler(&fakeChatService{}, "AutoCare", "", proxyPrefix)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "192.0.2.10:8080"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 192.0.2.11")
	if got := handler.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("trusted proxy resolved client IP %q, want 203.0.113.9", got)
	}

	req.RemoteAddr = "198.51.100.10:8080"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := handler.clientIP(req); got != "198.51.100.10" {
		t.Fatalf("untrusted remote address accepted forwarded IP %q", got)
	}
}
