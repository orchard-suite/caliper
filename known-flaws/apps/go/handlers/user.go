package handlers

import (
	"net/http"

	"example.com/app/service"
	"example.com/app/store"
)

type Handler struct {
	Svc  *service.UserService
	Repo store.Querier
}

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	store.Find(name)
}

func (h *Handler) Lookup(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	h.Svc.FindLookup(name)
}

func (h *Handler) Match(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	h.Repo.QueryMatch(name)
}

func (h *Handler) Filter(w http.ResponseWriter, r *http.Request) {
	q := service.UserQuery{Name: r.URL.Query().Get("name")}
	h.Svc.FindFilter(q)
}

func (h *Handler) Admins(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("name")
	h.Svc.FindAdmins()
}

func (h *Handler) Audit(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	h.Svc.FindAudit(name)
}

func (h *Handler) Exact(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	h.Svc.FindExact(name)
}
