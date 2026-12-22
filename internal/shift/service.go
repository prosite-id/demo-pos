package shift

// maxCash membatasi nominal kas (rupiah) agar penjumlahan tidak meluap.
const maxCash = 1_000_000_000_000

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// OpenInput adalah input buka shift; semua field wajib.
type OpenInput struct {
	RegisterID  *int64 `json:"register_id"`
	OpeningCash *int64 `json:"opening_cash"`
}

// CloseInput adalah input tutup shift: kas fisik hasil hitung kasir.
type CloseInput struct {
	ClosingCash *int64 `json:"closing_cash"`
}

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

func validCash(v *int64, field string) (int64, error) {
	if v == nil || *v < 0 || *v > maxCash {
		return 0, ValidationError(field + " wajib diisi, bilangan bulat rupiah 0 sampai 1.000.000.000.000")
	}
	return *v, nil
}

// Open membuka shift untuk kasir di cabangnya sendiri.
func (s *Service) Open(cashierID, branchID int64, in OpenInput) (Shift, error) {
	if in.RegisterID == nil || *in.RegisterID <= 0 {
		return Shift{}, ValidationError("register_id wajib diisi")
	}
	cash, err := validCash(in.OpeningCash, "opening_cash")
	if err != nil {
		return Shift{}, err
	}
	return s.store.Open(cashierID, branchID, *in.RegisterID, cash)
}

// Close menutup shift milik kasir.
func (s *Service) Close(id, cashierID int64, in CloseInput) (Shift, error) {
	cash, err := validCash(in.ClosingCash, "closing_cash")
	if err != nil {
		return Shift{}, err
	}
	return s.store.Close(id, cashierID, cash)
}

func (s *Service) Current(cashierID int64) (Shift, error) { return s.store.Current(cashierID) }
func (s *Service) Shift(id int64) (Shift, error)          { return s.store.Shift(id) }
