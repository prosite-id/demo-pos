package stock

import (
	"sort"
	"strings"
)

const (
	maxItems     = 200
	maxQuantity  = 1_000_000     // per baris penerimaan / hasil hitung fisik
	maxUnitCost  = 1_000_000_000 // rupiah per satuan; qty x harga tetap jauh di bawah batas int64
	maxRefLength = 100           // sama dengan CHECK penerimaan.referensi
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// ReceiptItemInput adalah satu baris barang masuk. Harga beli yang diisi menjadi harga beli master produk.
type ReceiptItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int64 `json:"quantity"`
	UnitCost  *int64 `json:"unit_cost"`
}

// ReceiptInput adalah satu penerimaan barang. Supplier opsional; Reference = nomor surat jalan/faktur.
type ReceiptInput struct {
	SupplierID *int64             `json:"supplier_id"`
	Reference  string             `json:"reference"`
	Items      []ReceiptItemInput `json:"items"`
}

// OpnameItemInput adalah hasil hitung fisik satu produk.
type OpnameItemInput struct {
	ProductID        *int64 `json:"product_id"`
	PhysicalQuantity *int64 `json:"physical_quantity"`
}

// OpnameInput adalah satu sesi stok opname.
type OpnameInput struct {
	Items []OpnameItemInput `json:"items"`
}

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// Receive mencatat barang masuk ke cabang branchID: menambah stok dan memperbarui harga beli produk.
func (s *Service) Receive(branchID, userID int64, in ReceiptInput) (Receipt, error) {
	if in.SupplierID != nil && *in.SupplierID <= 0 {
		return Receipt{}, ValidationError("supplier_id tidak valid")
	}
	ref := strings.TrimSpace(in.Reference)
	if len([]rune(ref)) > maxRefLength {
		return Receipt{}, ValidationError("reference maksimal 100 karakter")
	}
	if len(in.Items) == 0 || len(in.Items) > maxItems {
		return Receipt{}, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	seen := map[int64]bool{}
	lines := make([]Line, 0, len(in.Items))
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return Receipt{}, ValidationError("product_id wajib diisi")
		}
		if seen[*it.ProductID] {
			// Dua harga beli untuk satu produk dalam satu penerimaan membuat harga master ambigu.
			return Receipt{}, ValidationError("satu produk hanya boleh sekali per penerimaan")
		}
		seen[*it.ProductID] = true
		if it.Quantity == nil || *it.Quantity < 1 || *it.Quantity > maxQuantity {
			return Receipt{}, ValidationError("quantity wajib diisi, bilangan bulat 1 sampai 1.000.000")
		}
		if it.UnitCost == nil || *it.UnitCost < 0 || *it.UnitCost > maxUnitCost {
			return Receipt{}, ValidationError("unit_cost wajib diisi, bilangan bulat rupiah 0 sampai 1.000.000.000")
		}
		lines = append(lines, Line{ProductID: *it.ProductID, Quantity: *it.Quantity, UnitCost: *it.UnitCost})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].ProductID < lines[j].ProductID })
	return s.store.Receive(branchID, userID, in.SupplierID, ref, lines)
}

// CountStock mencatat stok opname di cabang branchID: stok sistem diganti jumlah fisik dan selisihnya dicatat.
func (s *Service) CountStock(branchID, userID int64, in OpnameInput) ([]Opname, error) {
	if len(in.Items) == 0 || len(in.Items) > maxItems {
		return nil, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	seen := map[int64]bool{}
	lines := make([]OpnameLine, 0, len(in.Items))
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return nil, ValidationError("product_id wajib diisi")
		}
		if seen[*it.ProductID] {
			return nil, ValidationError("satu produk hanya boleh sekali per sesi opname")
		}
		seen[*it.ProductID] = true
		if it.PhysicalQuantity == nil || *it.PhysicalQuantity < 0 || *it.PhysicalQuantity > maxQuantity {
			return nil, ValidationError("physical_quantity wajib diisi, bilangan bulat 0 sampai 1.000.000")
		}
		lines = append(lines, OpnameLine{ProductID: *it.ProductID, Physical: *it.PhysicalQuantity})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].ProductID < lines[j].ProductID })
	return s.store.CountStock(branchID, userID, lines)
}

func (s *Service) Receipt(id int64) (Receipt, error)       { return s.store.Receipt(id) }
func (s *Service) Receipts(p Page) ([]Receipt, int, error) { return s.store.Receipts(p) }
func (s *Service) Opnames(p Page) ([]Opname, int, error)   { return s.store.Opnames(p) }
func (s *Service) Alerts(p Page) ([]Alert, int, error)     { return s.store.Alerts(p) }
