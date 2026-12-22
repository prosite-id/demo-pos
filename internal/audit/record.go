// Package audit mencatat log aktivitas (audit trail) untuk stok, harga, dan void/refund serta menampilkannya
// untuk Owner (tabel log_aktivitas). Pencatatan ikut transaksi basis data perubahan yang dicatat.
package audit

import (
	"database/sql"
	"encoding/json"
)

// Aksi yang dicatat. Awalan sebelum titik adalah kelompok yang bisa disaring lewat ?action=.
const (
	ActionReceipt  = "stok.penerimaan"
	ActionOpname   = "stok.opname"
	ActionTransfer = "stok.transfer"
	ActionPrice    = "harga.ubah"
	ActionImport   = "produk.impor"
	ActionVoid     = "transaksi.void"
	ActionRefund   = "transaksi.refund"
)

// Entity yang dirujuk entri log.
const (
	EntityReceipt  = "penerimaan"
	EntityOpname   = "stok_opname"
	EntityTransfer = "transfer_cabang"
	EntityProduct  = "produk"
	EntitySale     = "transaksi"
)

// Execer dipenuhi *sql.Tx dan *sql.DB.
type Execer interface {
	Exec(string, ...any) (sql.Result, error)
}

// Entry adalah satu aktivitas. BranchID nol = tidak terikat cabang. Detail diserialisasi ke JSON.
type Entry struct {
	Action   string
	BranchID int64
	UserID   int64
	Entity   string
	EntityID int64
	Detail   any
}

// Record menulis entri log lewat x; panggil dengan transaksi perubahan agar keduanya berhasil atau gagal bersama.
func Record(x Execer, e Entry) error {
	detail := []byte("{}")
	if e.Detail != nil {
		var err error
		if detail, err = json.Marshal(e.Detail); err != nil {
			return err
		}
	}
	var branch any
	if e.BranchID != 0 {
		branch = e.BranchID
	}
	_, err := x.Exec(`INSERT INTO log_aktivitas (aksi, cabang_id, pengguna_id, entitas, entitas_id, rincian)
		VALUES (?, ?, ?, ?, ?, ?)`, e.Action, branch, e.UserID, e.Entity, e.EntityID, string(detail))
	return err
}

// PriceChange adalah perubahan satu harga: Old dan New dalam rupiah.
type PriceChange struct {
	Old int64 `json:"lama"`
	New int64 `json:"baru"`
}

// PriceDetail adalah rincian aksi harga.ubah; field yang tidak berubah dihilangkan. Source = master (diubah
// Owner) atau penerimaan (harga beli mengikuti penerimaan barang, Number = nomor penerimaan).
type PriceDetail struct {
	Source        string       `json:"sumber"`
	Number        string       `json:"nomor,omitempty"`
	PurchasePrice *PriceChange `json:"harga_beli,omitempty"`
	SellingPrice  *PriceChange `json:"harga_jual,omitempty"`
}

// Changed melaporkan apakah ada harga yang berubah.
func (d PriceDetail) Changed() bool { return d.PurchasePrice != nil || d.SellingPrice != nil }

// Diff mengembalikan perubahan dari before ke after, atau nil bila sama.
func Diff(before, after int64) *PriceChange {
	if before == after {
		return nil
	}
	return &PriceChange{Old: before, New: after}
}

// ReceiptItem adalah satu baris penerimaan dalam rincian stok.penerimaan.
type ReceiptItem struct {
	ProductID    int64 `json:"product_id"`
	Quantity     int64 `json:"quantity"`
	UnitCost     int64 `json:"unit_cost"`
	PreviousCost int64 `json:"previous_cost"`
}

// ReceiptDetail adalah rincian aksi stok.penerimaan. PurchaseID terisi bila penerimaan berasal dari PO.
type ReceiptDetail struct {
	Number     string        `json:"nomor"`
	SupplierID *int64        `json:"supplier_id"`
	PurchaseID *int64        `json:"pembelian_id"`
	Reference  string        `json:"reference"`
	Items      []ReceiptItem `json:"items"`
}

// RecordReceipt mencatat penerimaan barang (stok.penerimaan) dan, untuk tiap baris yang mengubah harga beli
// master produk, satu entri harga.ubah bersumber penerimaan.
func RecordReceipt(x Execer, branchID, userID, receiptID int64, d ReceiptDetail) error {
	if err := Record(x, Entry{Action: ActionReceipt, BranchID: branchID, UserID: userID,
		Entity: EntityReceipt, EntityID: receiptID, Detail: d}); err != nil {
		return err
	}
	for _, it := range d.Items {
		pd := PriceDetail{Source: "penerimaan", Number: d.Number, PurchasePrice: Diff(it.PreviousCost, it.UnitCost)}
		if !pd.Changed() {
			continue
		}
		if err := Record(x, Entry{Action: ActionPrice, BranchID: branchID, UserID: userID,
			Entity: EntityProduct, EntityID: it.ProductID, Detail: pd}); err != nil {
			return err
		}
	}
	return nil
}

// OpnameDetail adalah rincian aksi stok.opname untuk satu produk.
type OpnameDetail struct {
	ProductID  int64 `json:"product_id"`
	System     int64 `json:"jumlah_sistem"`
	Physical   int64 `json:"jumlah_fisik"`
	Difference int64 `json:"selisih"`
}

// TransferItem adalah satu baris transfer dalam rincian stok.transfer.
type TransferItem struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

// TransferDetail adalah rincian aksi stok.transfer.
type TransferDetail struct {
	Number       string         `json:"nomor"`
	FromBranchID int64          `json:"dari_cabang_id"`
	ToBranchID   int64          `json:"ke_cabang_id"`
	Items        []TransferItem `json:"items"`
}

// ImportDetail adalah rincian aksi produk.impor (impor produk dan stok awal dari Excel/CSV).
type ImportDetail struct {
	Created      int `json:"produk_baru"`
	Existing     int `json:"produk_sudah_ada"`
	StockSet     int `json:"stok_awal_diisi"`
	StockSkipped int `json:"stok_awal_dilewati"`
}

// ReverseDetail adalah rincian aksi transaksi.void dan transaksi.refund. UserID entri = kasir pengaju.
type ReverseDetail struct {
	Number     string `json:"nomor"`
	Reason     string `json:"alasan"`
	ApprovedBy int64  `json:"disetujui_oleh"`
	Total      int64  `json:"total"`
}
