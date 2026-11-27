package service

import (
	"context"
	"strconv"
)

// SetFiscalSettings actualiza las preferencias de IVA e IGTF. La tasa de IVA
// se mantiene por ahora en 16%; el IGTF nace apagado y solo debe activarse si
// el negocio está registrado como sujeto pasivo especial.
func (s *Service) SetFiscalSettings(ctx context.Context, pricesIncludeTax, igtfEnabled bool, igtfRateBP int) error {
	if igtfRateBP < 0 || igtfRateBP > 5000 {
		return FieldErrors{"igtf_rate": "La tasa de IGTF debe estar entre 0% y 50%."}
	}
	before, _ := s.Settings(ctx)
	if err := s.st.SetSetting(ctx, "prices_include_tax", strconv.FormatBool(pricesIncludeTax)); err != nil {
		return err
	}
	if err := s.st.SetSetting(ctx, "igtf_agent_enabled", strconv.FormatBool(igtfEnabled)); err != nil {
		return err
	}
	if err := s.st.SetSetting(ctx, "igtf_rate_bp", strconv.Itoa(igtfRateBP)); err != nil {
		return err
	}
	_ = s.auditRow(ctx, "settings", "fiscal", "update", map[string]any{
		"prices_include_tax": before.PricesIncludeTax,
		"igtf_enabled":       before.IGTFEnabled,
		"igtf_rate_bp":       before.IGTFRateBP,
	}, map[string]any{
		"prices_include_tax": pricesIncludeTax,
		"igtf_enabled":       igtfEnabled,
		"igtf_rate_bp":       igtfRateBP,
	})
	return nil
}
