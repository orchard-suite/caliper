package web

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"example.com/notes/store"
)

// Sessions answers whose token this is. It keeps only each token's hash.
type Sessions struct {
	DB *sql.DB
}

func (s *Sessions) Owner(ctx context.Context, token string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var owner string
	err := s.DB.QueryRowContext(ctx, "select owner from sessions where token_hash = $1 and ends_at > now()", hash[:]).Scan(&owner)
	return owner, err
}

type Server struct {
	Notes    *store.Notes
	Sessions *Sessions
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /notes", s.signedIn(s.list))
	mux.HandleFunc("DELETE /notes/{id}", s.signedIn(s.remove))
	return mux
}

// signedIn hands a request on with the person its bearer token belongs to.
func (s *Server) signedIn(next func(w http.ResponseWriter, r *http.Request, owner string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || token == "" {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		owner, err := s.Sessions.Owner(r.Context(), token)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		} else if err != nil {
			failed(w, err)
			return
		}
		next(w, r, owner)
	}
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, owner string) {
	notes, err := s.Notes.Of(r.Context(), owner, r.URL.Query().Get("words"))
	if err != nil {
		failed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(notes)
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request, owner string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "no such note", http.StatusNotFound)
		return
	}
	gone, err := s.Notes.Remove(r.Context(), owner, id)
	if err != nil {
		failed(w, err)
		return
	}
	if !gone {
		http.Error(w, "no such note", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func failed(w http.ResponseWriter, err error) {
	log.Printf("a request failed: %v", err)
	http.Error(w, "something went wrong", http.StatusInternalServerError)
}
