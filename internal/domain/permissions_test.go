package domain

import "testing"

func TestRolePermissionMatrix(t *testing.T) {
	cases := []struct {
		role       string
		permission Permission
		want       bool
	}{
		{RoleSocio, PermInventoryManage, true},
		{RoleSocio, PermBillingManage, true},
		{RoleSocio, PermSettingsManage, true},
		{RoleAlmacen, PermInventoryManage, true},
		{RoleAlmacen, PermReceiptsManage, true},
		{RoleAlmacen, PermBillingView, true},
		{RoleAlmacen, PermBillingManage, false},
		{RoleAlmacen, PermUsersManage, false},
		{RoleFacturacion, PermInventoryView, true},
		{RoleFacturacion, PermInventoryManage, false},
		{RoleFacturacion, PermReceiptsView, true},
		{RoleFacturacion, PermReceiptsManage, false},
		{RoleFacturacion, PermBillingManage, true},
		{RoleFacturacion, PermCostsView, false},
		{RoleDoctor, PermInventoryView, true},
		{RoleDoctor, PermCostsView, false},
		{RoleDoctor, PermBillingView, false},
		{RoleDoctor, PermReceiptsView, false},
		{"desconocido", PermInventoryView, false},
	}
	for _, tc := range cases {
		if got := Can(tc.role, tc.permission); got != tc.want {
			t.Errorf("Can(%q, %q) = %v, esperado %v", tc.role, tc.permission, got, tc.want)
		}
	}
}

func TestPermissionsForUnknownRoleIsEmpty(t *testing.T) {
	if perms := PermissionsFor("desconocido"); perms != (Permissions{}) {
		t.Fatalf("rol desconocido recibió permisos: %+v", perms)
	}
}
