// Package adminapi exposes the minimal HTTP administration and backup API.
package adminapi

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Server serves admin endpoints guarded by an admin bearer token.
type Server struct {
	Token   string
	DB      *store.DB
	Backups *backup.Service
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /api/admin/users", s.auth(s.addUser))
	mux.HandleFunc("POST /api/admin/backups", s.auth(s.createBackup))
	mux.HandleFunc("GET /api/admin/backups", s.auth(s.listBackups))
	mux.HandleFunc("GET /api/admin/backups/{name}/download", s.auth(s.downloadBackup))
	mux.HandleFunc("GET /api/admin/backups/{name}/verify", s.auth(s.verifyBackup))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		if len(token) > 7 && token[:7] == "Bearer " {
			token = token[7:]
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) != 1 {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) addUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" {
		http.Error(w, `{"error":"email and password required"}`, http.StatusBadRequest)
		return
	}
	if err := s.DB.AddUser(r.Context(), body.Email, body.Password, body.IsAdmin); err != nil {
		http.Error(w, `{"error":"failed to create user"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	info, err := s.Backups.Create(r.Context())
	if err != nil {
		http.Error(w, `{"error":"backup failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) {
	items, err := s.Backups.List()
	if err != nil {
		http.Error(w, `{"error":"list failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	f, err := s.Backups.Open(r.PathValue("name"))
	if err != nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	defer f.Close()
	if backup.IsEncryptedArchiveName(r.PathValue("name")) {
		w.Header().Set("Content-Type", "application/octet-stream")
	} else {
		w.Header().Set("Content-Type", "application/zip")
	}
	http.ServeContent(w, r, r.PathValue("name"), time.Time{}, f)
}

func (s *Server) verifyBackup(w http.ResponseWriter, r *http.Request) {
	m, err := s.Backups.Verify(r.PathValue("name"))
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": len(m.Files)})
}
