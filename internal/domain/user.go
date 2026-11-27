package domain

import "time"

// Roles del sistema. El orden de privilegio es socio > almacen/facturacion > doctor.
const (
	RoleSocio       = "socio"
	RoleDoctor      = "doctor"
	RoleAlmacen     = "almacen"
	RoleFacturacion = "facturacion"
)

// Roles lista los roles válidos en el orden en que se presentan.
var Roles = []string{RoleSocio, RoleDoctor, RoleAlmacen, RoleFacturacion}

// RoleLabel devuelve el nombre legible del rol.
func RoleLabel(role string) string {
	switch role {
	case RoleSocio:
		return "Socio / Administrador"
	case RoleDoctor:
		return "Doctor / Cirujano"
	case RoleAlmacen:
		return "Almacén / Instrumentista"
	case RoleFacturacion:
		return "Facturación / Caja"
	default:
		return role
	}
}

// ValidRole informa si el rol es conocido.
func ValidRole(role string) bool {
	for _, r := range Roles {
		if r == role {
			return true
		}
	}
	return false
}

// User es una cuenta del grupo médico.
type User struct {
	ID           string
	Username     string
	DisplayName  string
	Email        string
	Role         string
	PasswordHash string
	IsActive     bool
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Permissions devuelve el conjunto por defecto del rol del usuario.
func (u User) Permissions() Permissions { return PermissionsFor(u.Role) }

// CanSeeCosts indica si el usuario puede ver costos y márgenes.
func (u User) CanSeeCosts() bool { return u.Permissions().CostsView }

// CanManageUsers indica si el usuario administra cuentas, ajustes y auditoría.
func (u User) CanManageUsers() bool { return u.Permissions().UsersManage }

// CanWriteInventory indica si el usuario puede mutar catálogo y stock.
func (u User) CanWriteInventory() bool { return u.Permissions().InventoryManage }

// CanReadReceipts indica si el usuario puede consultar importaciones.
func (u User) CanReadReceipts() bool { return u.Permissions().ReceiptsView }

// CanWriteReceipts indica si el usuario puede subir y confirmar recibos.
func (u User) CanWriteReceipts() bool { return u.Permissions().ReceiptsManage }

// CanReadBilling indica si el usuario puede consultar clientes y documentos.
func (u User) CanReadBilling() bool { return u.Permissions().BillingView }

// CanWriteBilling indica si el usuario puede emitir documentos y cobrar.
func (u User) CanWriteBilling() bool { return u.Permissions().BillingManage }

// Session es una sesión activa. El ID es el hash del token de la cookie.
type Session struct {
	ID        string
	UserID    string
	CSRFToken string
	IP        string
	UserAgent string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// AuditEntry es una fila del visor de auditoría.
type AuditEntry struct {
	ID         string
	Entity     string
	EntityID   string
	Action     string
	BeforeJSON string
	AfterJSON  string
	UserID     string
	UserName   string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
}
