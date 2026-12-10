# AI CS Chatbot (initial development)

Prasyarat: Go 1.24+, Node 22+, Docker, Gemini API key.

```
cp .env.example .env   # isi GEMINI_API_KEY dan DB_PASSWORD
go mod download
make db && make seed && make api
make web               # terminal lain, http://localhost:5173
```

Untuk menjalankan API dalam container gunakan `make api-container`. Akses API lokal tersedia pada `http://localhost:8080`.

## Spesifikasi dan sesi
- Model default mengikuti spesifikasi: `gemini-2.5-flash`, `text-embedding-004` (768 dimensi), dan temperature `0.15`.
- Browser menyimpan UUID sesi serta token akses acak terpisah. Database hanya menyimpan hash token; token wajib dikirim sebagai `Authorization: Bearer ...` untuk chat dan history.
- Jika database sudah ada sebelum kolom token ditambahkan, jalankan migrasi `migrations/002_conversation_access_tokens.sql` pada database tersebut. Percakapan lama tanpa token perlu dimulai ulang.
- `TRUSTED_PROXIES` menerima daftar CIDR proxy yang dipercaya, dipisahkan koma. Header `X-Forwarded-For` diabaikan jika koneksi bukan dari salah satu proxy tersebut.
- Tes integrasi PostgreSQL/SSE dapat dijalankan pada database tes terpisah dengan `TEST_DATABASE_URL` terisi sebelum `go test ./...`.

## Pekerjaan lanjutan
- Kalibrasi threshold retrieval `0.65` dengan FAQ dan pertanyaan nyata; sapaan umum dapat memerlukan alur khusus.
- Prompt-injection matching deterministik hanya mencakup pola umum. System instruction tetap menjadi guardrail utama dan perlu evaluasi berkala.
- Ganti FAQ contoh pada `cmd/seeder` dengan sumber data operasional resmi sebelum deployment.
