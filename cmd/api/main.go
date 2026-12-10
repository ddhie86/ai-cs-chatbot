// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	deliveryHttp "ai-cs-chatbot/internal/delivery/http"
	"ai-cs-chatbot/internal/service/ai"
	"ai-cs-chatbot/internal/service/chat"
	"github.com/jackc/pgx/v5/pgxpool"
)

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", getEnvOrDefault("CORS_ORIGIN", "http://localhost:5173"))
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func getEnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func trustedProxyPrefixes(raw string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES contains invalid CIDR %q: %w", entry, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

func buildDatabaseDSN() string {
	host := getEnvOrDefault("DB_HOST", "127.0.0.1")
	port := getEnvOrDefault("DB_PORT", "5432")
	dbName := getEnvOrDefault("DB_NAME", "catalog")
	user := getEnvOrDefault("DB_USER", "catalog")
	password := os.Getenv("DB_PASSWORD")
	sslMode := getEnvOrDefault("DB_SSLMODE", "disable")
	sslRootCert := os.Getenv("DB_SSLROOTCERT")

	userInfo := url.QueryEscape(user)
	if password != "" {
		userInfo += ":" + url.QueryEscape(password)
	}

	dsn := fmt.Sprintf("postgres://%s@%s:%s/%s?sslmode=%s", userInfo, host, port, dbName, sslMode)
	if sslRootCert != "" {
		dsn += "&sslrootcert=" + url.QueryEscape(sslRootCert)
	}
	return dsn
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dbURL := buildDatabaseDSN()

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		log.Fatal("Variabel lingkungan GEMINI_API_KEY belum disetel")
	}

	brandName := os.Getenv("BRAND_NAME")
	if brandName == "" {
		brandName = "AutoCare"
	}

	adminContact := os.Getenv("ADMIN_CONTACT")
	if adminContact == "" {
		adminContact = "https://wa.me/628123456789"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dbPool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("Gagal inisialisasi koneksi pgxpool: %v", err)
	}
	defer dbPool.Close()

	if err := dbPool.Ping(ctx); err != nil {
		log.Fatalf("Gagal ping basis data PostgreSQL: %v", err)
	}
	log.Println("✓ Terhubung ke PostgreSQL & pgvector")

	aiService, err := ai.NewGeminiClient(context.Background(), apiKey,
		getEnvOrDefault("GEMINI_CHAT_MODEL", "gemini-2.5-flash"),
		getEnvOrDefault("GEMINI_EMBED_MODEL", "text-embedding-004"))
	if err != nil {
		log.Fatalf("Gagal inisialisasi Gemini Client: %v", err)
	}
	log.Println("✓ Google Gemini GenAI Client siap")

	trustedProxies, err := trustedProxyPrefixes(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		log.Fatal(err)
	}
	orchestrator := chat.NewChatOrchestrator(dbPool, aiService)
	chatHandler := deliveryHttp.NewChatHandler(orchestrator, brandName, adminContact, trustedProxies...)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"ai-cs-chatbot"}`))
	})
	mux.HandleFunc("GET /api/v1/chat/history/{conversation_id}", chatHandler.HandleHistory)
	mux.HandleFunc("POST /api/v1/chat/stream", chatHandler.HandleStreamChat)

	server := &http.Server{
		Addr:        ":" + port,
		Handler:     corsMiddleware(mux),
		ReadTimeout: 30 * time.Second,
		// Leave WriteTimeout unset to prevent SSE streams from being interrupted.
		IdleTimeout: 120 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("🚀 Server backend AI Customer Service aktif di port %s", port)
		serverErrors <- server.ListenAndServe()
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Fatal error pada server: %v", err)
		}
	case sig := <-shutdown:
		log.Printf("Menerima sinyal shutdown: %v. Memulai graceful shutdown...", sig)
		ctxShutdown, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelShutdown()

		if err := server.Shutdown(ctxShutdown); err != nil {
			log.Printf("Paksa mematikan server: %v", err)
			_ = server.Close()
		}
		log.Println("Server berhasil dihentikan secara aman.")
	}
}
