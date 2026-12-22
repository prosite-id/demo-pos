package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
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
	ID          int64        `json:"id"`
	Username    string       `json:"username"`
	Name        string       `json:"name"`
	Role        Role         `json:"role"`
	BranchID    int64        `json:"branch_id,omitempty"`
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
	userMgmt := func(f http.HandlerFunc) http.Handler { return h.Require(PermUserManage, f) }
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.Handle("POST /api/auth/logout", h.Authenticated(http.HandlerFunc(h.logout)))
	mux.Handle("GET /api/auth/me", h.Authenticated(http.HandlerFunc(h.me)))
	mux.Handle("POST /api/auth/password", h.Authenticated(http.HandlerFunc(h.changePassword)))
	mux.Handle("POST /api/auth/supervisor-approval", h.Require(PermVoidRequest, http.HandlerFunc(h.approve)))
	mux.Handle("POST /api/auth/unlock-ip", userMgmt(h.unlockIP))
	mux.Handle("GET /api/users", userMgmt(h.listUsers))
	mux.Handle("POST /api/users", userMgmt(h.createUser))
	mux.Handle("PATCH /api/users/{id}", userMgmt(h.updateUser))
	mux.Handle("POST /api/users/{id}/activate", userMgmt(h.setActive(true)))
	mux.Handle("POST /api/users/{id}/deactivate", userMgmt(h.setActive(false)))
	mux.Handle("POST /api/users/{id}/credentials", userMgmt(h.resetCredentials))
	mux.Handle("POST /api/users/{id}/unlock", userMgmt(h.unlock))
}

// ConsumeApproval menghabiskan token persetujuan supervisor (sekali pakai) untuk endpoint void/refund
// di paket lain; mengembalikan supervisor yang menyetujui.
func (h *Handler) ConsumeApproval(token string, requester User, action string, transaksiID int64) (User, error) {
	return h.svc.ConsumeApproval(token, requester, action, transaksiID)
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

// clientIP menentukan IP klien untuk pembatasan percobaan: alamat koneksi, atau (bila dikonfigurasi lewat
// SetClientIPHeader) nilai header dari reverse proxy tepercaya. Header yang bukan IP sah diabaikan.
func (h *Handler) clientIP(r *http.Request) string {
	if name := h.svc.ipHeader; name != "" {
		parts := strings.Split(r.Header.Get(name), ",")
		if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	tok, exp, u, err := h.svc.Login(in.Username, in.Password, h.clientIP(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "expires_at": exp.UTC().Format(time.RFC3339), "user": view(u)})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if err := h.svc.Logout(u); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	writeJSON(w, http.StatusOK, view(u))
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, _ := UserFrom(r.Context())
	if err := h.svc.ChangePassword(u, in.Current, in.New); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Supervisor  string `json:"supervisor"`
		PIN         string `json:"pin"`
		Password    string `json:"password"`
		Action      string `json:"action"`
		TransaksiID int64  `json:"transaksi_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, _ := UserFrom(r.Context())
	tok, exp, err := h.svc.Approve(u, in.Supervisor, in.PIN, in.Password, in.Action, in.TransaksiID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approval_token": tok, "expires_at": exp.UTC().Format(time.RFC3339)})
}

func (h *Handler) listUsers(w http.ResponseWriter, _ *http.Request) {
	users, err := h.svc.ListUsers()
	if err != nil {
		writeServiceError(w, err)
		return
	}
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

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in UserPatch
	if !decode(w, r, &in) {
		return
	}
	u, err := h.svc.UpdateUser(id, in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view(u))
}

func (h *Handler) setActive(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		actor, _ := UserFrom(r.Context())
		if err := h.svc.SetActive(actor, id, active); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) resetCredentials(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		PIN      string `json:"pin"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.ResetCredentials(id, in.Password, in.PIN); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) unlock(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Unlock(id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) unlockIP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IP string `json:"ip"`
	}
	if !decode(w, r, &in) {
		return
	}
	ip := net.ParseIP(strings.TrimSpace(in.IP))
	if ip == nil {
		writeError(w, http.StatusBadRequest, "ip tidak valid")
		return
	}
	h.svc.UnlockIP(ip.String())
	w.WriteHeader(http.StatusNoContent)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return 0, false
	}
	return id, true
}

// decode membaca satu objek JSON (maks 16 KiB), menolak field asing dan data tambahan setelahnya.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "isi permintaan tidak valid")
		return false
	}
	return true
}

func writeServiceError(w http.ResponseWriter, err error) {
	var ve ValidationError
	var le *LockedError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.As(err, &le):
		secs := int64((le.RetryAfter + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.FormatInt(max(secs, 1), 10))
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, ErrUsernameTaken), errors.Is(err, ErrLastOwner):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrUserNotFound), errors.Is(err, ErrTransaksiInvalid):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrBranchNotFound), errors.Is(err, ErrSelfDeactivate):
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
