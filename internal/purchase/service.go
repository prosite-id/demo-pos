package purchase

import (
	"sort"
	"strings"

	"app/internal/stock"
)

const (
	maxItems     = 200
	maxQuantity  = 1_000_000     // per baris PO / penerimaan
	maxUnitCost  = 1_000_000_000 // rupiah per satuan; qty x harga tetap jauh di bawah batas int64
	maxRefLength = 100           // sama dengan CHECK penerimaan.referensi
	maxName      = 200
	maxPhone     = 30
	maxAddress   = 500
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// SupplierInput adalah supplier baru; hanya nama yang wajib.
type SupplierInput struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
}

// SupplierUpdate adalah perubahan sebagian supplier; kolom yang tidak dikirim tidak diubah.
type SupplierUpdate struct {
	Name    *string `json:"name"`
	Phone   *string `json:"phone"`
	Address *string `json:"address"`
	Active  *bool   `json:"active"`
}

// PurchaseItemInput adalah satu baris PO; UnitCost = harga beli yang dipesan.
type PurchaseItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int64 `json:"quantity"`
	UnitCost  *int64 `json:"unit_cost"`
}

// PurchaseInput adalah satu PO baru. Send true = langsung berstatus dipesan, selain itu draf.
// BranchID hanya dipakai Owner (tidak terikat cabang); Kepala Toko selalu memakai cabangnya.
type PurchaseInput struct {
	BranchID   *int64              `json:"branch_id"`
	SupplierID *int64              `json:"supplier_id"`
	Send       bool                `json:"send"`
	Items      []PurchaseItemInput `json:"items"`
}

// ReceiveItemInput adalah satu baris penerimaan PO; UnitCost kosong = pakai harga PO.
type ReceiveItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int64 `json:"quantity"`
	UnitCost  *int64 `json:"unit_cost"`
}

// ReceiveInput adalah satu penerimaan (bisa sebagian) dari PO; Reference = nomor surat jalan/faktur,
// kosong = nomor PO.
type ReceiveInput struct {
	Reference string             `json:"reference"`
	Items     []ReceiveItemInput `json:"items"`
}

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

func validText(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if len([]rune(v)) > max {
		return "", ValidationError(field + " terlalu panjang")
	}
	return v, nil
}

func (s *Service) CreateSupplier(in SupplierInput) (Supplier, error) {
	name, err := validText("name", in.Name, maxName)
	if err != nil {
		return Supplier{}, err
	}
	if name == "" {
		return Supplier{}, ValidationError("name wajib diisi")
	}
	phone, err := validText("phone", in.Phone, maxPhone)
	if err != nil {
		return Supplier{}, err
	}
	address, err := validText("address", in.Address, maxAddress)
	if err != nil {
		return Supplier{}, err
	}
	return s.store.CreateSupplier(name, phone, address)
}

func (s *Service) UpdateSupplier(id int64, in SupplierUpdate) (Supplier, error) {
	if in.Name == nil && in.Phone == nil && in.Address == nil && in.Active == nil {
		return Supplier{}, ValidationError("tidak ada perubahan")
	}
	var p SupplierPatch
	p.Active = in.Active
	for _, f := range []struct {
		field string
		in    *string
		out   **string
		max   int
	}{
		{"name", in.Name, &p.Name, maxName},
		{"phone", in.Phone, &p.Phone, maxPhone},
		{"address", in.Address, &p.Address, maxAddress},
	} {
		if f.in == nil {
			continue
		}
		v, err := validText(f.field, *f.in, f.max)
		if err != nil {
			return Supplier{}, err
		}
		if f.field == "name" && v == "" {
			return Supplier{}, ValidationError("name wajib diisi")
		}
		*f.out = &v
	}
	return s.store.UpdateSupplier(id, p)
}

// Create menyimpan PO untuk cabang branchID (sudah ditentukan handler menurut peran).
func (s *Service) Create(branchID, userID int64, in PurchaseInput) (Purchase, error) {
	if in.SupplierID == nil || *in.SupplierID <= 0 {
		return Purchase{}, ValidationError("supplier_id wajib diisi")
	}
	if len(in.Items) == 0 || len(in.Items) > maxItems {
		return Purchase{}, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	seen := map[int64]bool{}
	lines := make([]Line, 0, len(in.Items))
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return Purchase{}, ValidationError("product_id wajib diisi")
		}
		if seen[*it.ProductID] {
			return Purchase{}, ValidationError("satu produk hanya boleh sekali per PO")
		}
		seen[*it.ProductID] = true
		if it.Quantity == nil || *it.Quantity < 1 || *it.Quantity > maxQuantity {
			return Purchase{}, ValidationError("quantity wajib diisi, bilangan bulat 1 sampai 1.000.000")
		}
		if it.UnitCost == nil || *it.UnitCost < 0 || *it.UnitCost > maxUnitCost {
			return Purchase{}, ValidationError("unit_cost wajib diisi, bilangan bulat rupiah 0 sampai 1.000.000.000")
		}
		lines = append(lines, Line{ProductID: *it.ProductID, Quantity: *it.Quantity, UnitCost: *it.UnitCost})
	}
	status := StatusDraft
	if in.Send {
		status = StatusOrdered
	}
	return s.store.Create(branchID, userID, *in.SupplierID, status, lines)
}

// Receive menerima barang dari PO id di cabang branchID: menambah stok dan memperbarui harga beli produk.
func (s *Service) Receive(id, branchID, userID int64, in ReceiveInput) (stock.Receipt, error) {
	ref, err := validText("reference", in.Reference, maxRefLength)
	if err != nil {
		return stock.Receipt{}, ValidationError("reference maksimal 100 karakter")
	}
	if len(in.Items) == 0 || len(in.Items) > maxItems {
		return stock.Receipt{}, ValidationError("items wajib diisi, 1 sampai 200 baris")
	}
	seen := map[int64]bool{}
	lines := make([]ReceiveLine, 0, len(in.Items))
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			return stock.Receipt{}, ValidationError("product_id wajib diisi")
		}
		if seen[*it.ProductID] {
			return stock.Receipt{}, ValidationError("satu produk hanya boleh sekali per penerimaan")
		}
		seen[*it.ProductID] = true
		if it.Quantity == nil || *it.Quantity < 1 || *it.Quantity > maxQuantity {
			return stock.Receipt{}, ValidationError("quantity wajib diisi, bilangan bulat 1 sampai 1.000.000")
		}
		if it.UnitCost != nil && (*it.UnitCost < 0 || *it.UnitCost > maxUnitCost) {
			return stock.Receipt{}, ValidationError("unit_cost bilangan bulat rupiah 0 sampai 1.000.000.000")
		}
		lines = append(lines, ReceiveLine{ProductID: *it.ProductID, Quantity: *it.Quantity, UnitCost: it.UnitCost})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].ProductID < lines[j].ProductID })
	return s.store.Receive(id, branchID, userID, ref, lines)
}

func (s *Service) Supplier(id int64) (Supplier, error)       { return s.store.Supplier(id) }
func (s *Service) Suppliers(p Page) ([]Supplier, int, error) { return s.store.Suppliers(p) }
func (s *Service) Purchase(id int64) (Purchase, error)       { return s.store.Purchase(id) }
func (s *Service) Purchases(p Page) ([]Purchase, int, error) { return s.store.Purchases(p) }
func (s *Service) Send(id int64) (Purchase, error)           { return s.store.Send(id) }
func (s *Service) Cancel(id int64) (Purchase, error)         { return s.store.Cancel(id) }
