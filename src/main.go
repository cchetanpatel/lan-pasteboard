
package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"io/fs"
	"path/filepath"
	_ "modernc.org/sqlite"
)

//go:embed web/*
var web embed.FS

type Submission struct {
	ID        int64     `json:"id"`
	Content   string    `json:"content"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
}

type App struct {
	db       *sql.DB
	hub      *Hub
	maxBytes int64
	pageSize int
}

type Hub struct {
	mu      sync.Mutex
	clients map[chan struct{}]struct{}
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[chan struct{}]struct{}),
	}
}

func (h *Hub) Subscribe() chan struct{} {
	ch := make(chan struct{}, 1)

	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()

	return ch
}

func (h *Hub) Unsubscribe(ch chan struct{}) {
	h.mu.Lock()
	delete(h.clients, ch)
	close(ch)
	h.mu.Unlock()
}

func (h *Hub) Broadcast() {
	h.mu.Lock()
	defer h.mu.Unlock()

	for ch := range h.clients {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v, err := strconv.Atoi(os.Getenv(key))
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func main() {
	dbPath := getenv("DB_PATH", "/data/pasteboard.db")

	if err := os.MkdirAll(filepath.Dir(dbPath), 0750); err != nil {
	    log.Fatal("Cannot create database directory: ", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA busy_timeout=5000;

		CREATE TABLE IF NOT EXISTS submissions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			content TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_created
		ON submissions(id DESC);
	`); err != nil {
		log.Fatal("Database initialization: ", err)
	}

	app := &App{
		db:       db,
		hub:      NewHub(),
		maxBytes: int64(envInt("MAX_SUBMISSION_BYTES", 1048576)),
		pageSize: envInt("INITIAL_PAGE_SIZE", 500),
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/submissions", app.list)
	mux.HandleFunc("POST /api/submissions", app.create)
	mux.HandleFunc("DELETE /api/submissions/{id}", app.delete)
	mux.HandleFunc("DELETE /api/submissions", app.clear)
	mux.HandleFunc("GET /api/events", app.events)

	webFS, err := fs.Sub(web, "web")
	if err != nil {
	    log.Fatal(err)
	}

	mux.Handle("GET /", http.FileServer(http.FS(webFS)))

	server := &http.Server{
		Addr:              getenv("LISTEN_ADDR", ":8080"),
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Println("LAN Pasteboard listening on", server.Addr)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(
		context.Background(), 10*time.Second,
	)
	defer cancel()

	server.Shutdown(ctx)
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`
		SELECT id, content, label, created_at
		FROM submissions
		ORDER BY id DESC
		LIMIT ?
	`, a.pageSize)

	if err != nil {
		http.Error(w, "Database error", 500)
		return
	}
	defer rows.Close()

	items := make([]Submission, 0)

	for rows.Next() {
		var item Submission
		var created string

		if err := rows.Scan(
			&item.ID,
			&item.Content,
			&item.Label,
			&created,
		); err != nil {
			http.Error(w, "Database error", 500)
			return
		}

		item.CreatedAt, _ = time.Parse(
			time.RFC3339Nano, created,
		)

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		http.Error(w, "Database error", 500)
		return
	}

	jsonResponse(w, 200, items)
}

func (a *App) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a.maxBytes+8192)

	var input struct {
		Content string `json:"content"`
		Label   string `json:"label"`
	}

	decoder := json.NewDecoder(r.Body)

	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}

	if strings.TrimSpace(input.Content) == "" {
		http.Error(w, "Content cannot be empty", 400)
		return
	}

	if int64(len(input.Content)) > a.maxBytes {
		http.Error(w, "Submission too large", 413)
		return
	}

	input.Label = strings.TrimSpace(input.Label)

	if len(input.Label) > 80 {
		input.Label = input.Label[:80]
	}

	now := time.Now().UTC()

	result, err := a.db.Exec(`
		INSERT INTO submissions (content, label, created_at)
		VALUES (?, ?, ?)
	`,
		input.Content,
		input.Label,
		now.Format(time.RFC3339Nano),
	)

	if err != nil {
		http.Error(w, "Could not save submission", 500)
		return
	}

	id, err := result.LastInsertId()
	if err != nil {
		http.Error(w, "Could not retrieve submission ID", 500)
		return
	}

	a.hub.Broadcast()

	jsonResponse(w, 201, Submission{
		ID:        id,
		Content:   input.Content,
		Label:     input.Label,
		CreatedAt: now,
	})
}

func (a *App) delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)

	if err != nil || id <= 0 {
		http.Error(w, "Invalid ID", 400)
		return
	}

	result, err := a.db.Exec(
		"DELETE FROM submissions WHERE id = ?", id,
	)

	if err != nil {
		http.Error(w, "Delete failed", 500)
		return
	}

	n, _ := result.RowsAffected()

	if n == 0 {
		http.Error(w, "Not found", 404)
		return
	}

	a.hub.Broadcast()
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) clear(w http.ResponseWriter, r *http.Request) {
	_, err := a.db.Exec("DELETE FROM submissions")

	if err != nil {
		http.Error(w, "Clear failed", 500)
		return
	}

	a.hub.Broadcast()
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)

	if !ok {
		http.Error(w, "Streaming unsupported", 500)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := a.hub.Subscribe()
	defer a.hub.Unsubscribe(ch)

	fmt.Fprint(w, "event: connected\ndata: {}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case <-ch:
			fmt.Fprint(w, "event: changed\ndata: {}\n\n")
			flusher.Flush()

		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func jsonResponse(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		w.Header().Set(
			"Content-Security-Policy",
			"default-src 'self'; "+
				"script-src 'self'; "+
				"style-src 'self'; "+
				"connect-src 'self'; "+
				"base-uri 'none'; "+
				"frame-ancestors 'none'",
		)

		next.ServeHTTP(w, r)
	})
}
