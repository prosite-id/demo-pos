package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

type ctxKey struct{}

// UserFrom mengambil pengguna terautentikasi yang dipasang oleh Authenticated/Require.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// UserView adalah bentuk pengguna yang aman dikirim ke klien (tanpa hash).
type UserView struct {
	ID          string       `json:"id"`
	Username    string       `json:"username"`
	Name        string       `json:"name"`
	Role        Role         `json:"role"`
	BranchID    string       `json:"branch_id,omitempty"`
	Active      bool         `json:"active"`
	Permissions []Permission `json:"permissions"`
}

func view(u User) UserView {
	return UserView{
		ID: u.ID, Username: u.Username, Name: u.Name, Role: u.Role,
		BranchID: u.BranchID, Active: u.Active, Permissions: u.Role.Permissions(),
	}
}

// Handler memasang endpoint autentikasi dan manajemen pengguna.
type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.Handle("GET /api/auth/me", h.Authenticated(http.HandlerFunc(h.me)))
	mux.Handle("POST /api/auth/supervisor-approval", h.Require(PermVoidRequest, http.HandlerFunc(h.approve)))
	mux.Handle("GET /api/users", h.Require(PermUserManage, http.HandlerFunc(h.listUsers)))
	mux.Handle("POST /api/users", h.Require(PermUserManage, http.HandlerFunc(h.createUser)))
	mux.Handle("POST /api/users/{id}/deactivate", h.Require(PermUserManage, http.HandlerFunc(h.deactivateUser)))
}

// Authenticated menolak (401) permintaan tanpa token akses sah, lalu memasang pengguna ke context.
func (h *Handler) Authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeError(w, http.StatusUnauthorized, "token tidak ada")
			return
		}
		u, err := h.svc.Authenticate(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// Require = Authenticated + cek hak; peran tanpa hak itu mendapat 403.
func (h *Handler) Require(perm Permission, next http.Handler) http.Handler {
	return h.Authenticated(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := UserFrom(r.Context())
		if !u.Role.Can(perm) {
			writeError(w, http.StatusForbidden, "peran tidak berwenang untuk aksi ini")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	tok, exp, u, err := h.svc.Login(in.Username, in.Password)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "expires_at": exp.UTC().Format(time.RFC3339), "user": view(u)})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	writeJSON(w, http.StatusOK, view(u))
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Supervisor string `json:"supervisor"`
		PIN        string `json:"pin"`
		Password   string `json:"password"`
		Action     string `json:"action"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, _ := UserFrom(r.Context())
	tok, exp, err := h.svc.Approve(u, in.Supervisor, in.PIN, in.Password, in.Action)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approval_token": tok, "expires_at": exp.UTC().Format(time.RFC3339)})
}

func (h *Handler) listUsers(w http.ResponseWriter, _ *http.Request) {
	users := h.svc.ListUsers()
	out := make([]UserView, 0, len(users))
	for _, u := range users {
		out = append(out, view(u))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	var in NewUser
	if !decode(w, r, &in) {
		return
	}
	u, err := h.svc.CreateUser(in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view(u))
}

func (h *Handler) deactivateUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := UserFrom(r.Context())
	if err := h.svc.DeactivateUser(actor, r.PathValue("id")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "isi permintaan tidak valid")
		return false
	}
	return true
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, ErrLocked):
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, ErrUsernameTaken):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrSelfDeactivate):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "kesalahan server")
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
