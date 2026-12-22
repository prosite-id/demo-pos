package product

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidationError dikembalikan untuk input yang tidak sah (HTTP 400).
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	maxNameLen     = 200
	maxUnitLen     = 20
	maxCategoryLen = 50
	maxPrice       = 10_000_000_000 // Rp10 miliar per satuan; jauh di atas harga wajar, mencegah luapan total
	maxMinimum     = 1_000_000
	defaultUnit    = "pcs"
)

var (
	skuRe     = regexp.MustCompile(`^[A-Z0-9._-]{1,50}$`)
	barcodeRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,50}$`)
)

// Service memegang validasi input; penyimpanan ada di Store.
type Service struct{ store *Store }

func NewService(store *Store) *Service { return &Service{store: store} }

// NewProduct adalah input pembuatan produk. Unit kosong menjadi "pcs"; barcode kosong berarti tanpa barcode.
type NewProduct struct {
	SKU           string `json:"sku"`
	Barcode       string `json:"barcode"`
	Name          string `json:"name"`
	Unit          string `json:"unit"`
	Category      string `json:"category"`
	PurchasePrice int64  `json:"purchase_price"`
	SellingPrice  int64  `json:"selling_price"`
}

// ProductPatch adalah perubahan parsial; field nil tidak diubah. SKU tidak bisa diganti.
// Barcode berisi string kosong untuk menghapus barcode.
type ProductPatch struct {
	Barcode       *string `json:"barcode"`
	Name          *string `json:"name"`
	Unit          *string `json:"unit"`
	Category      *string `json:"category"`
	PurchasePrice *int64  `json:"purchase_price"`
	SellingPrice  *int64  `json:"selling_price"`
}

// ChangesPrice melaporkan apakah patch menyentuh harga (butuh hak price.manage).
func (p ProductPatch) ChangesPrice() bool { return p.PurchasePrice != nil || p.SellingPrice != nil }

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ValidationError("nama wajib diisi, maksimal 200 karakter")
	}
	return name, nil
}

func validUnit(unit string) (string, error) {
	unit = strings.TrimSpace(unit)
	if unit == "" || utf8.RuneCountInString(unit) > maxUnitLen || strings.IndexFunc(unit, unicode.IsControl) >= 0 {
		return "", ValidationError("satuan 1-20 karakter")
	}
	return unit, nil
}

func validCategory(category string) (string, error) {
	category = strings.TrimSpace(category)
	if utf8.RuneCountInString(category) > maxCategoryLen || strings.IndexFunc(category, unicode.IsControl) >= 0 {
		return "", ValidationError("kategori maksimal 50 karakter")
	}
	return category, nil
}

func validSKU(sku string) (string, error) {
	sku = strings.ToUpper(strings.TrimSpace(sku))
	if !skuRe.MatchString(sku) {
		return "", ValidationError("SKU 1-50 karakter: huruf, angka, titik, garis bawah, atau strip")
	}
	return sku, nil
}

// validBarcode mengizinkan string kosong (tanpa barcode).
func validBarcode(code string) (string, error) {
	code = strings.TrimSpace(code)
	if code != "" && !barcodeRe.MatchString(code) {
		return "", ValidationError("barcode maksimal 50 karakter: huruf, angka, titik, garis bawah, atau strip")
	}
	return code, nil
}

func validPrice(label string, v int64) error {
	if v < 0 || v > maxPrice {
		return ValidationError(label + " harus bilangan bulat rupiah 0 sampai 10.000.000.000")
	}
	return nil
}

func (s *Service) Products(f ListFilter) ([]Product, int, error) {
	f.Query, f.Category = strings.TrimSpace(f.Query), strings.TrimSpace(f.Category)
	return s.store.Products(f)
}

func (s *Service) Product(id int64) (Product, error) {
	return s.store.Product(id)
}

func (s *Service) ByBarcode(code string) (Product, error) {
	return s.store.ByBarcode(strings.TrimSpace(code))
}

func (s *Service) SetActive(id int64, active bool) error {
	return s.store.SetActive(id, active)
}

func (s *Service) SetMinimum(branchID, productID, minimum int64) (StockItem, error) {
	if minimum < 0 || minimum > maxMinimum {
		return StockItem{}, ValidationError("minimum harus bilangan bulat 0 sampai 1.000.000")
	}
	return s.store.SetMinimum(branchID, productID, minimum)
}

func (s *Service) Stock(branchID int64, f ListFilter) ([]StockItem, int, error) {
	f.Query, f.Category = strings.TrimSpace(f.Query), strings.TrimSpace(f.Category)
	return s.store.Stock(branchID, f)
}

func (s *Service) CreateProduct(in NewProduct) (Product, error) {
	sku, err := validSKU(in.SKU)
	if err != nil {
		return Product{}, err
	}
	barcode, err := validBarcode(in.Barcode)
	if err != nil {
		return Product{}, err
	}
	name, err := validName(in.Name)
	if err != nil {
		return Product{}, err
	}
	if strings.TrimSpace(in.Unit) == "" {
		in.Unit = defaultUnit
	}
	unit, err := validUnit(in.Unit)
	if err != nil {
		return Product{}, err
	}
	category, err := validCategory(in.Category)
	if err != nil {
		return Product{}, err
	}
	if err := validPrice("harga beli", in.PurchasePrice); err != nil {
		return Product{}, err
	}
	if err := validPrice("harga jual", in.SellingPrice); err != nil {
		return Product{}, err
	}
	return s.store.CreateProduct(Product{
		SKU: sku, Barcode: barcode, Name: name, Unit: unit, Category: category,
		PurchasePrice: in.PurchasePrice, SellingPrice: in.SellingPrice,
	})
}

// UpdateProduct menerapkan patch p; userID adalah pelaku perubahan untuk log aktivitas harga.
func (s *Service) UpdateProduct(id, userID int64, p ProductPatch) (Product, error) {
	if p.Barcode == nil && p.Name == nil && p.Unit == nil && p.Category == nil && !p.ChangesPrice() {
		return Product{}, ValidationError("isi minimal satu field yang diubah")
	}
	var sp storePatch
	if p.Barcode != nil {
		b, err := validBarcode(*p.Barcode)
		if err != nil {
			return Product{}, err
		}
		sp.SetBarcode, sp.Barcode = true, b
	}
	if p.Name != nil {
		n, err := validName(*p.Name)
		if err != nil {
			return Product{}, err
		}
		sp.Name = &n
	}
	if p.Unit != nil {
		u, err := validUnit(*p.Unit)
		if err != nil {
			return Product{}, err
		}
		sp.Unit = &u
	}
	if p.Category != nil {
		c, err := validCategory(*p.Category)
		if err != nil {
			return Product{}, err
		}
		sp.Category = &c
	}
	if p.PurchasePrice != nil {
		if err := validPrice("harga beli", *p.PurchasePrice); err != nil {
			return Product{}, err
		}
		sp.PurchasePrice = p.PurchasePrice
	}
	if p.SellingPrice != nil {
		if err := validPrice("harga jual", *p.SellingPrice); err != nil {
			return Product{}, err
		}
		sp.SellingPrice = p.SellingPrice
	}
	return s.store.UpdateProduct(id, userID, sp)
}
