package audit

import (
	"regexp"
	"time"
)

const dateLayout = "2006-01-02"

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

var (
	actionRe = regexp.MustCompile(`^[a-z_]{1,25}(\.[a-z_]{1,25})?$`)
	entityRe = regexp.MustCompile(`^[a-z_]{1,50}$`)
)

// Query adalah permintaan daftar log. From dan To (YYYY-MM-DD, UTC, keduanya inklusif) opsional.
type Query struct {
	Action, Entity   string
	BranchID, UserID int64
	EntityID         int64
	From, To         string
	Limit, Offset    int
}

// Service memegang validasi input; pembacaan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// List memvalidasi q lalu mengembalikan satu halaman log beserta jumlah total.
func (s *Service) List(q Query) ([]Item, int, error) {
	f := Filter{Action: q.Action, BranchID: q.BranchID, UserID: q.UserID, Entity: q.Entity, EntityID: q.EntityID,
		Limit: q.Limit, Offset: q.Offset}
	if q.Action != "" && !actionRe.MatchString(q.Action) {
		return nil, 0, ValidationError("action tidak valid")
	}
	if q.Entity != "" && !entityRe.MatchString(q.Entity) {
		return nil, 0, ValidationError("entity tidak valid")
	}
	if q.EntityID != 0 && q.Entity == "" {
		return nil, 0, ValidationError("entity_id butuh entity")
	}
	var from, to time.Time
	var err error
	if q.From != "" {
		if from, err = time.Parse(dateLayout, q.From); err != nil {
			return nil, 0, ValidationError("from harus berformat YYYY-MM-DD")
		}
		f.FromTime = from.Format("2006-01-02T15:04:05Z")
	}
	if q.To != "" {
		if to, err = time.Parse(dateLayout, q.To); err != nil {
			return nil, 0, ValidationError("to harus berformat YYYY-MM-DD")
		}
		f.ToTime = to.AddDate(0, 0, 1).Format("2006-01-02T15:04:05Z")
	}
	if q.From != "" && q.To != "" && to.Before(from) {
		return nil, 0, ValidationError("to tidak boleh sebelum from")
	}
	return s.store.List(f)
}
