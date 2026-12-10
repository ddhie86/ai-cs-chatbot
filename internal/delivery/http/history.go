// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"ai-cs-chatbot/internal/service/chat"
	"github.com/jackc/pgx/v5"
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func (h *ChatHandler) HandleHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("conversation_id")
	if !uuidRe.MatchString(id) {
		http.Error(w, "UUID tidak valid", http.StatusBadRequest)
		return
	}
	tokenHash, ok := accessTokenHash(r)
	if !ok {
		http.Error(w, "Token sesi tidak valid", http.StatusUnauthorized)
		return
	}
	status, msgs, err := h.orchestrator.History(r.Context(), id, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, chat.ErrConversationAccessDenied) {
		http.Error(w, "Percakapan tidak ditemukan", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Internal Processing Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"conversation_id": id, "status": status, "messages": msgs})
}
