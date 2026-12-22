package auth

// Role adalah salah satu dari tiga peran POS Modern.
type Role string

const (
	RoleKasir      Role = "kasir"
	RoleKepalaToko Role = "kepala_toko"
	RoleOwner      Role = "owner"
)

// Permission adalah satu hak akses yang dicek endpoint.
type Permission string

const (
	PermShiftOpen     Permission = "shift.open"
	PermShiftClose    Permission = "shift.close"
	PermSaleCreate    Permission = "sale.create"
	PermSaleHold      Permission = "sale.hold"
	PermReceiptPrint  Permission = "receipt.print"
	PermHistoryView   Permission = "history.view"
	PermVoidRequest   Permission = "void.request"
	PermVoidApprove   Permission = "void.approve"
	PermStockView     Permission = "stock.view"
	PermStockReceive  Permission = "stock.receive"
	PermStockOpname   Permission = "stock.opname"
	PermStockTransfer Permission = "stock.transfer"
	PermPurchase      Permission = "purchase.manage"
	PermDashboard     Permission = "dashboard.view"
	PermProductManage Permission = "product.manage"
	PermPriceManage   Permission = "price.manage"
	PermPromoManage   Permission = "promo.manage"
	PermReportView    Permission = "report.view"
	PermUserManage    Permission = "user.manage"
	PermSettings      Permission = "settings.manage"
	PermBranchManage  Permission = "branch.manage"
	PermAuditView     Permission = "audit.view"
)

// Kasir sengaja tidak punya hak menghapus transaksi atau mengubah harga manual.
// Owner hanya melihat stok, tidak mengubahnya (asumsi di docs/alur-layar.md).
var rolePermissions = map[Role]map[Permission]bool{
	RoleKasir: set(
		PermShiftOpen, PermShiftClose, PermSaleCreate, PermSaleHold,
		PermReceiptPrint, PermHistoryView, PermVoidRequest,
	),
	RoleKepalaToko: set(
		PermReceiptPrint, PermHistoryView, PermVoidApprove,
		PermStockView, PermStockReceive, PermStockOpname, PermStockTransfer,
		PermPurchase,
	),
	RoleOwner: set(
		PermReceiptPrint, PermHistoryView, PermStockView, PermPurchase,
		PermDashboard, PermProductManage, PermPriceManage, PermPromoManage,
		PermReportView, PermUserManage, PermSettings, PermBranchManage, PermAuditView,
	),
}

func set(perms ...Permission) map[Permission]bool {
	m := make(map[Permission]bool, len(perms))
	for _, p := range perms {
		m[p] = true
	}
	return m
}

// Valid melaporkan apakah r salah satu peran yang dikenal.
func (r Role) Valid() bool {
	_, ok := rolePermissions[r]
	return ok
}

// Can melaporkan apakah peran r memegang hak p.
func (r Role) Can(p Permission) bool {
	return rolePermissions[r][p]
}

// Permissions mengembalikan seluruh hak peran r (urut tetap).
func (r Role) Permissions() []Permission {
	var out []Permission
	for _, p := range allPermissions {
		if r.Can(p) {
			out = append(out, p)
		}
	}
	return out
}

var allPermissions = []Permission{
	PermShiftOpen, PermShiftClose, PermSaleCreate, PermSaleHold,
	PermReceiptPrint, PermHistoryView, PermVoidRequest, PermVoidApprove,
	PermStockView, PermStockReceive, PermStockOpname, PermStockTransfer,
	PermPurchase, PermDashboard, PermProductManage, PermPriceManage,
	PermPromoManage, PermReportView, PermUserManage, PermSettings, PermBranchManage, PermAuditView,
}
