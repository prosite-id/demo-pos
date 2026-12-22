package promo

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	maxNameLen      = 200
	maxNominal      = 10_000_000_000 // sama dengan batas harga produk
	maxPercent      = 100
	dateLayout      = "2006-01-02"
	maxLineDiscount = 1_000_000_000_000_000 // batas nilai baris penjualan (sale.maxAmount); mencegah luapan
)

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// NewPromo adalah input pembuatan promo. ProductID/BranchID kosong = semua produk/semua cabang.
type NewPromo struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Value     int64  `json:"value"`
	ProductID *int64 `json:"product_id"`
	BranchID  *int64 `json:"branch_id"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

// PromoPatch adalah perubahan parsial; field nil tidak diubah. Cakupan produk/cabang tidak bisa diganti:
// buat promo baru dan nonaktifkan yang lama.
type PromoPatch struct {
	Name      *string `json:"name"`
	Type      *string `json:"type"`
	Value     *int64  `json:"value"`
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ValidationError("name wajib diisi, maksimal 200 karakter")
	}
	return name, nil
}

func validDate(label, s string) (string, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil || t.Format(dateLayout) != s {
		return "", ValidationError(label + " harus berformat YYYY-MM-DD")
	}
	return s, nil
}

// validate memeriksa promo utuh (dipakai untuk pembuatan dan hasil gabungan patch).
func validate(p Promo) (Promo, error) {
	var err error
	if p.Name, err = validName(p.Name); err != nil {
		return Promo{}, err
	}
	switch p.Type {
	case TypePercent:
		if p.Value < 1 || p.Value > maxPercent {
			return Promo{}, ValidationError("value untuk promo persen harus bilangan bulat 1 sampai 100")
		}
	case TypeNominal:
		if p.Value < 1 || p.Value > maxNominal {
			return Promo{}, ValidationError("value untuk promo nominal harus bilangan bulat rupiah 1 sampai 10.000.000.000")
		}
	default:
		return Promo{}, ValidationError("type harus persen atau nominal")
	}
	if p.StartDate, err = validDate("start_date", p.StartDate); err != nil {
		return Promo{}, err
	}
	if p.EndDate, err = validDate("end_date", p.EndDate); err != nil {
		return Promo{}, err
	}
	if p.EndDate < p.StartDate {
		return Promo{}, ValidationError("end_date tidak boleh sebelum start_date")
	}
	return p, nil
}

func (s *Service) Promos(f ListFilter) ([]Promo, int, error) { return s.store.List(f) }

func (s *Service) Promo(id int64) (Promo, error) { return s.store.Get(id) }

// Running mengembalikan promo yang berlaku hari ini (WIB); branchID > 0 menyaring ke cabang itu.
func (s *Service) Running(branchID int64, limit, offset int) ([]Promo, int, error) {
	return s.store.List(ListFilter{RunningOn: Today(), BranchID: branchID, Limit: limit, Offset: offset})
}

func (s *Service) SetActive(id int64, active bool) error { return s.store.SetActive(id, active) }

func (s *Service) Create(in NewPromo) (Promo, error) {
	p, err := validate(Promo{Name: in.Name, Type: in.Type, Value: in.Value, StartDate: in.StartDate, EndDate: in.EndDate})
	if err != nil {
		return Promo{}, err
	}
	if in.ProductID != nil {
		if ok, err := s.store.ProductExists(*in.ProductID); err != nil {
			return Promo{}, err
		} else if !ok {
			return Promo{}, ValidationError("product_id tidak ditemukan")
		}
		p.ProductID = in.ProductID
	}
	if in.BranchID != nil {
		if ok, err := s.store.BranchExists(*in.BranchID); err != nil {
			return Promo{}, err
		} else if !ok {
			return Promo{}, ValidationError("branch_id tidak ditemukan")
		}
		p.BranchID = in.BranchID
	}
	return s.store.Create(p)
}

func (s *Service) Update(id int64, in PromoPatch) (Promo, error) {
	if in.Name == nil && in.Type == nil && in.Value == nil && in.StartDate == nil && in.EndDate == nil {
		return Promo{}, ValidationError("isi minimal satu field yang diubah")
	}
	p, err := s.store.Get(id)
	if err != nil {
		return Promo{}, err
	}
	if in.Name != nil {
		p.Name = *in.Name
	}
	if in.Type != nil {
		p.Type = *in.Type
	}
	if in.Value != nil {
		p.Value = *in.Value
	}
	if in.StartDate != nil {
		p.StartDate = *in.StartDate
	}
	if in.EndDate != nil {
		p.EndDate = *in.EndDate
	}
	if p, err = validate(p); err != nil {
		return Promo{}, err
	}
	return s.store.Update(p)
}

// LineDiscount menghitung potongan satu baris penjualan (rupiah bulat, tidak pernah melebihi nilai baris).
// Persen: persen dari nilai baris, dibulatkan ke rupiah terdekat. Nominal: potongan per satuan,
// paling banyak seharga satuan itu.
func LineDiscount(kind string, value, unitPrice, quantity int64) int64 {
	lineValue := unitPrice * quantity
	if lineValue <= 0 || lineValue > maxLineDiscount {
		return 0
	}
	switch kind {
	case TypePercent:
		return (lineValue*value + 50) / 100
	case TypeNominal:
		return min(value, unitPrice) * quantity
	}
	return 0
}
