package sale

import (
	"sort"
	"strings"

	"app/internal/auth"
)

const (
	maxItems        = 200
	maxQuantity     = 10_000
	maxAmount       = 1_000_000_000_000_000 // batas total/nominal (rupiah); jauh di atas harga wajar, mencegah luapan
	maxRefLength    = 100
	maxReasonLength = 500 // sama dengan CHECK void_refund.alasan
)

// Metode pembayaran fase 1. Kartu/QRIS lewat EDC dicatat manual (nominal + nomor referensi).
const (
	MethodCash     = "tunai"
	MethodQRIS     = "qris"
	MethodTransfer = "transfer"
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// ItemInput adalah satu baris keranjang. Harga tidak diterima dari klien: selalu harga jual master produk.
type ItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int64 `json:"quantity"`
}

// PaymentInput adalah satu pembayaran. Untuk tunai, Amount boleh melebihi sisa tagihan (selisihnya kembalian).
type PaymentInput struct {
	Method    string `json:"method"`
	Amount    *int64 `json:"amount"`
	Reference string `json:"reference"`
}

// CreateInput adalah penjualan langsung lunas.
type CreateInput struct {
	Items    []ItemInput    `json:"items"`
	Payments []PaymentInput `json:"payments"`
}

// HoldInput menahan keranjang tanpa pembayaran.
type HoldInput struct {
	Items []ItemInput `json:"items"`
}

// PayInput melunasi transaksi yang ditahan.
type PayInput struct {
	Payments []PaymentInput `json:"payments"`
}

// ReverseInput adalah permintaan void/refund: token dari POST /api/auth/supervisor-approval (sekali pakai,
// terikat pada kasir, aksi, dan transaksi) beserta alasan untuk jejak audit.
type ReverseInput struct {
	ApprovalToken string `json:"approval_token"`
	Reason        string `json:"reason"`
}

// Line adalah baris keranjang tervalidasi (produk unik).
type Line struct{ ProductID, Quantity int64 }

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// Create mencatat penjualan lunas dan mengurangi stok cabang kasir.
func (s *Service) Create(cashierID int64, in CreateInput) (Sale, error) {
	lines, err := validLines(in.Items)
	if err != nil {
		return Sale{}, err
	}
	pays, err := validPayments(in.Payments)
	if err != nil {
		return Sale{}, err
	}
	return s.store.Sell(cashierID, lines, pays)
}

// Hold menahan keranjang di shift terbuka kasir. Stok belum berkurang sampai transaksi dibayar.
func (s *Service) Hold(cashierID int64, in HoldInput) (Sale, error) {
	lines, err := validLines(in.Items)
	if err != nil {
		return Sale{}, err
	}
	return s.store.Hold(cashierID, lines)
}

// Pay melunasi transaksi ditahan milik kasir.
func (s *Service) Pay(id, cashierID int64, in PayInput) (Sale, error) {
	pays, err := validPayments(in.Payments)
	if err != nil {
		return Sale{}, err
	}
	return s.store.Pay(id, cashierID, pays)
}

// Reverse me-void atau me-refund transaksi selesai milik kasir (action = auth.ActionVoid/ActionRefund).
// approve menghabiskan token persetujuan supervisor dan mengembalikan ID supervisor; ia dipanggil setelah
// transaksi lolos pemeriksaan agar token tidak terbuang untuk transaksi yang memang tidak bisa dibatalkan.
func (s *Service) Reverse(id, cashierID int64, action string, in ReverseInput, approve func() (int64, error)) (Sale, error) {
	var status string
	switch action {
	case auth.ActionVoid:
		status = StatusVoid
	case auth.ActionRefund:
		status = StatusRefund
	default:
		return Sale{}, ValidationError("action harus void atau refund")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || len([]rune(reason)) > maxReasonLength {
		return Sale{}, ValidationError("reason wajib diisi, maksimal 500 karakter")
	}
	if strings.TrimSpace(in.ApprovalToken) == "" {
		return Sale{}, ValidationError("approval_token wajib diisi")
	}
	if err := s.store.Reversible(id, cashierID); err != nil {
		return Sale{}, err
	}
	supervisorID, err := approve()
	if err != nil {
		return Sale{}, err
	}
	return s.store.Reverse(id, cashierID, status, reason, supervisorID)
}

func (s *Service) Sale(id int64) (Sale, error)            { return s.store.Sale(id) }
func (s *Service) Held(cashierID int64) ([]Sale, error)   { return s.store.Held(cashierID) }
func (s *Service) List(f ListFilter) ([]Sale, int, error) { return s.store.List(f) }

// validLines memeriksa keranjang dan menggabungkan baris berproduk sama (urut produk agar deterministik).
func validLines(items []ItemInput) ([]Line, error) {
	if len(items) == 0 || len(items) > maxItems {
		return nil, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	qty := map[int64]int64{}
	for _, it := range items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return nil, ValidationError("product_id wajib diisi")
		}
		if it.Quantity == nil || *it.Quantity < 1 || *it.Quantity > maxQuantity {
			return nil, ValidationError("quantity wajib diisi, bilangan bulat 1 sampai 10.000")
		}
		qty[*it.ProductID] += *it.Quantity
		if qty[*it.ProductID] > maxQuantity {
			return nil, ValidationError("jumlah satu produk maksimal 10.000")
		}
	}
	lines := make([]Line, 0, len(qty))
	for id, q := range qty {
		lines = append(lines, Line{ProductID: id, Quantity: q})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].ProductID < lines[j].ProductID })
	return lines, nil
}

// Payment adalah satu pembayaran tervalidasi.
type Payment struct {
	Method    string `json:"method"`
	Amount    int64  `json:"amount"`
	Reference string `json:"reference"`
}

// validPayments memeriksa bentuk pembayaran saja; kecukupan terhadap total diperiksa di settle.
// Satu metode hanya boleh muncul sekali.
func validPayments(in []PaymentInput) ([]Payment, error) {
	if len(in) > 3 {
		return nil, ValidationError("payments maksimal satu per metode")
	}
	seen := map[string]bool{}
	out := make([]Payment, 0, len(in))
	for _, p := range in {
		switch p.Method {
		case MethodCash, MethodQRIS, MethodTransfer:
		default:
			return nil, ValidationError("method harus tunai, qris, atau transfer")
		}
		if seen[p.Method] {
			return nil, ValidationError("satu metode pembayaran hanya boleh sekali")
		}
		seen[p.Method] = true
		if p.Amount == nil || *p.Amount < 1 || *p.Amount > maxAmount {
			return nil, ValidationError("amount wajib diisi, bilangan bulat rupiah lebih dari 0")
		}
		ref := strings.TrimSpace(p.Reference)
		if len([]rune(ref)) > maxRefLength {
			return nil, ValidationError("reference maksimal 100 karakter")
		}
		if p.Method != MethodCash && ref == "" {
			return nil, ValidationError("reference (nomor referensi EDC/transfer) wajib untuk qris dan transfer")
		}
		out = append(out, Payment{Method: p.Method, Amount: *p.Amount, Reference: ref})
	}
	return out, nil
}

// settle mencocokkan pembayaran dengan total. Pembayaran non-tunai tidak boleh melebihi total; sisanya
// harus ditutup tunai, dan kelebihan tunai menjadi kembalian. Yang disimpan untuk tunai adalah nominal
// bersih (tanpa kembalian) agar kas shift yang diharapkan = kas awal + tunai tersimpan.
func settle(total int64, pays []Payment) (stored []Payment, change int64, err error) {
	var noncash, cash int64
	for _, p := range pays {
		if p.Method == MethodCash {
			cash += p.Amount
		} else {
			noncash += p.Amount
		}
	}
	if noncash > total {
		return nil, 0, ValidationError("pembayaran non-tunai melebihi total")
	}
	rest := total - noncash
	switch {
	case cash < rest:
		return nil, 0, ValidationError("pembayaran kurang dari total")
	case rest == 0 && cash > 0:
		return nil, 0, ValidationError("pembayaran tunai tidak diperlukan, total sudah tertutup")
	}
	for _, p := range pays {
		if p.Method == MethodCash {
			p.Amount = rest
		}
		stored = append(stored, p)
	}
	return stored, cash - rest, nil
}
