package domain

// Permission identifica una capacidad concreta del sistema. El servidor la
// valida en cada ruta y las plantillas la usan para mostrar u ocultar acciones.
type Permission string

const (
	PermInventoryView   Permission = "inventory:view"
	PermInventoryManage Permission = "inventory:manage"
	PermCostsView       Permission = "costs:view"
	PermReceiptsView    Permission = "receipts:view"
	PermReceiptsManage  Permission = "receipts:manage"
	PermBillingView     Permission = "billing:view"
	PermBillingManage   Permission = "billing:manage"
	PermUsersManage     Permission = "users:manage"
	PermAuditView       Permission = "audit:view"
	PermSettingsManage  Permission = "settings:manage"
)

// Permissions es el conjunto de capacidades que un rol trae por defecto.
// No hay editor granular por usuario: el rol determina el conjunto completo.
type Permissions struct {
	InventoryView   bool
	InventoryManage bool
	CostsView       bool
	ReceiptsView    bool
	ReceiptsManage  bool
	BillingView     bool
	BillingManage   bool
	UsersManage     bool
	AuditView       bool
	SettingsManage  bool
}

// rolePermissions es la única fuente de verdad de la matriz de roles.
//
//	Socio       → todo.
//	Almacén     → inventario y compras; no factura ni administra.
//	Facturación → consulta inventario y compras; emite y cobra documentos.
//	Doctor      → solo consulta el catálogo, sin costos.
var rolePermissions = map[string]Permissions{
	RoleSocio: {
		InventoryView:   true,
		InventoryManage: true,
		CostsView:       true,
		ReceiptsView:    true,
		ReceiptsManage:  true,
		BillingView:     true,
		BillingManage:   true,
		UsersManage:     true,
		AuditView:       true,
		SettingsManage:  true,
	},
	RoleAlmacen: {
		InventoryView:   true,
		InventoryManage: true,
		CostsView:       true,
		ReceiptsView:    true,
		ReceiptsManage:  true,
		BillingView:     true,
	},
	RoleFacturacion: {
		InventoryView: true,
		ReceiptsView:  true,
		BillingView:   true,
		BillingManage: true,
	},
	RoleDoctor: {
		InventoryView: true,
	},
}

// PermissionsFor devuelve el conjunto por defecto del rol. Un rol desconocido
// no recibe ninguna capacidad.
func PermissionsFor(role string) Permissions {
	return rolePermissions[role]
}

// Can indica si el rol tiene una capacidad concreta.
func Can(role string, permission Permission) bool {
	perms := rolePermissions[role]
	switch permission {
	case PermInventoryView:
		return perms.InventoryView
	case PermInventoryManage:
		return perms.InventoryManage
	case PermCostsView:
		return perms.CostsView
	case PermReceiptsView:
		return perms.ReceiptsView
	case PermReceiptsManage:
		return perms.ReceiptsManage
	case PermBillingView:
		return perms.BillingView
	case PermBillingManage:
		return perms.BillingManage
	case PermUsersManage:
		return perms.UsersManage
	case PermAuditView:
		return perms.AuditView
	case PermSettingsManage:
		return perms.SettingsManage
	default:
		return false
	}
}

// RoleSummary describe en una línea las funciones por defecto del rol.
func RoleSummary(role string) string {
	switch role {
	case RoleSocio:
		return "Todo: inventario, facturación, usuarios, ajustes y respaldos."
	case RoleAlmacen:
		return "Inventario y compras; no emite documentos ni administra cuentas."
	case RoleFacturacion:
		return "Documentos, clientes y cobranza; consulta inventario sin editarlo."
	case RoleDoctor:
		return "Solo consulta el catálogo; no ve costos ni facturación."
	default:
		return ""
	}
}
