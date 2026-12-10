// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"
	"google.golang.org/genai"
)

type RawFAQDocument struct {
	Category string                 `json:"category"`
	Title    string                 `json:"title"`
	Content  string                 `json:"content"`
	Metadata map[string]interface{} `json:"metadata"`
}

func getEnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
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

func chunkText(text string, maxChars int, overlap int) []string {
	if maxChars <= 0 {
		return nil
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= maxChars {
		overlap = maxChars - 1
	}

	paragraphs := strings.Split(text, "\n\n")
	var chunks []string
	var current strings.Builder

	for _, p := range paragraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		runes := []rune(p)
		if len(runes) > maxChars {
			if current.Len() > 0 {
				chunks = append(chunks, current.String())
				current.Reset()
			}
			for start := 0; start < len(runes); {
				end := min(start+maxChars, len(runes))
				chunks = append(chunks, string(runes[start:end]))
				if end == len(runes) {
					break
				}
				start = end - overlap
			}
			continue
		}

		currentRunes := []rune(current.String())
		separatorLength := 0
		if len(currentRunes) > 0 {
			separatorLength = 2
		}
		if len(currentRunes)+separatorLength+len(runes) > maxChars && len(currentRunes) > 0 {
			chunks = append(chunks, current.String())
			carryLength := min(overlap, maxChars-len(runes)-2, len(currentRunes))
			if carryLength < 0 {
				carryLength = 0
			}
			current.Reset()
			if carryLength > 0 {
				current.WriteString(string(currentRunes[len(currentRunes)-carryLength:]))
			}
		}
		if current.Len() > 0 {
			current.WriteString("\n\n")
		}
		current.WriteString(p)
	}
	if current.Len() > 0 {
		chunks = append(chunks, current.String())
	}
	return chunks
}

type indexedChunk struct {
	title   string
	content string
	vector  pgvector.Vector
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return fmt.Errorf("variabel lingkungan GEMINI_API_KEY belum disetel")
	}

	dbURL := buildDatabaseDSN()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("gagal terhubung ke database pool: %w", err)
	}
	defer pool.Close()

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return fmt.Errorf("gagal inisialisasi Gemini Client: %w", err)
	}

	sampleDocuments := []RawFAQDocument{
		{
			Category: "Operational",
			Title:    "Jam Operasional Layanan dan Bengkel",
			Content:  "Bengkel resmi dan layanan konsultasi kami beroperasi dari hari Senin hingga Sabtu mulai pukul 08:00 WIB hingga 17:00 WIB. Khusus hari Minggu dan libur nasional, operasional bengkel offline tutup, namun pengaduan darurat tetap dapat diajukan via tiket online.",
			Metadata: map[string]interface{}{"source": "sop_internal_2025"},
		},
		{
			Category: "Payment",
			Title:    "Metode Pembayaran dan Pengembalian Dana (Refund)",
			Content:  "Kami menerima pembayaran via Transfer Bank Virtual Account, Kartu Kredit (Visa/Mastercard), dan QRIS resmi. Permohonan refund hanya dapat diproses untuk pesanan yang dibatalkan sebelum pengiriman barang, dengan masa investigasi maksimal 3x24 jam kerja. Pengembalian dana akan dikirimkan ke rekening asal pembeli.",
			Metadata: map[string]interface{}{"source": "finance_policy_v2"},
		},
		{
			Category: "Warranty",
			Title:    "Ketentuan Klaim Garansi Suku Cadang",
			Content:  "Seluruh suku cadang orisinal memiliki garansi resmi 12 bulan atau 20.000 km (tergantung mana yang tercapai lebih dulu). Garansi tidak berlaku apabila terjadi modifikasi kelistrikan di luar bengkel resmi atau kerusakan fisik akibat kecelakaan fatal.",
			Metadata: map[string]interface{}{"source": "warranty_rules"},
		},
	}

	dim := int32(768)
	embedModel := getEnvOrDefault("GEMINI_EMBED_MODEL", "text-embedding-004")

	fmt.Printf("Memulai proses ingestion %d dokumen master...\n", len(sampleDocuments))

	for _, doc := range sampleDocuments {
		chunks := chunkText(doc.Content, 400, 50)
		indexed := make([]indexedChunk, 0, len(chunks))
		for idx, chunk := range chunks {
			chunkTitle := doc.Title
			if len(chunks) > 1 {
				chunkTitle = fmt.Sprintf("%s (Bagian %d)", doc.Title, idx+1)
			}

			resp, err := client.Models.EmbedContent(ctx, embedModel, []*genai.Content{
				{Parts: []*genai.Part{{Text: chunk}}},
			}, &genai.EmbedContentConfig{OutputDimensionality: &dim})
			if err != nil {
				return fmt.Errorf("gagal embed chunk [%s]: %w", chunkTitle, err)
			}
			if len(resp.Embeddings) == 0 || resp.Embeddings[0] == nil {
				return fmt.Errorf("embedding kosong untuk chunk [%s]", chunkTitle)
			}

			indexed = append(indexed, indexedChunk{
				title:   chunkTitle,
				content: chunk,
				vector:  pgvector.NewVector(resp.Embeddings[0].Values),
			})

			if idx < len(chunks)-1 {
				time.Sleep(300 * time.Millisecond)
			}
		}

		metaBytes, err := json.Marshal(doc.Metadata)
		if err != nil {
			return fmt.Errorf("gagal encode metadata [%s]: %w", doc.Title, err)
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("gagal memulai transaksi [%s]: %w", doc.Title, err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM knowledge_base WHERE title = $1 OR title LIKE $1 || ' (Bagian %'`, doc.Title); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("gagal mengganti dokumen lama [%s]: %w", doc.Title, err)
		}
		for _, chunk := range indexed {
			_, err := tx.Exec(ctx, `
				INSERT INTO knowledge_base (category, title, content, embedding, metadata, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
				doc.Category, chunk.title, chunk.content, chunk.vector, metaBytes)
			if err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("gagal menyimpan chunk [%s]: %w", chunk.title, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("gagal menyelesaikan ingestion [%s]: %w", doc.Title, err)
		}
		for _, chunk := range indexed {
			fmt.Printf("✓ Berhasil mengindeks: [%s] -> %s\n", doc.Category, chunk.title)
		}
	}
	fmt.Println("Ingestion knowledge base selesai.")
	return nil
}
