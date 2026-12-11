package web

import (
	"errors"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"surgistock/internal/service"
	"surgistock/internal/store"
)

// supplierPaymentCreate registra un pago total o parcial a una factura de
// compra, con comprobante opcional.
func (s *Server) supplierPaymentCreate(w http.ResponseWriter, r *http.Request) {
	importID := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+1<<20)
	if err := r.ParseMultipartForm(maxImageBytes + 1<<20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		s.redirectWith(w, r, "/importaciones/"+importID,
			"El comprobante supera el límite de 5 MB.", "err")
		return
	}

	amount, err := parseMoneyToCents(formString(r, "amount"))
	if err != nil || amount == nil {
		s.redirectWith(w, r, "/importaciones/"+importID, "Monto de pago inválido.", "err")
		return
	}
	var rate *int64
	if raw := strings.TrimSpace(formString(r, "rate")); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || value <= 0 {
			s.redirectWith(w, r, "/importaciones/"+importID, "Tasa de pago inválida.", "err")
			return
		}
		micros := int64(value*1_000_000 + 0.5)
		rate = &micros
	}
	paidAt, err := parseDate(formString(r, "paid_at"))
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+importID, "La fecha del pago no es válida.", "err")
		return
	}

	filename, mime := "", ""
	if file, header, ferr := r.FormFile("receipt"); ferr == nil {
		file.Close()
		filename, mime, err = s.savePaymentReceipt(header)
		if err != nil {
			s.redirectWith(w, r, "/importaciones/"+importID, err.Error(), "err")
			return
		}
	} else if !errors.Is(ferr, http.ErrMissingFile) && !errors.Is(ferr, http.ErrNotMultipart) {
		s.redirectWith(w, r, "/importaciones/"+importID, "No se pudo leer el comprobante.", "err")
		return
	}

	_, err = s.svc.AddSupplierPayment(r.Context(), importID, service.SupplierPaymentInput{
		Amount:          *amount,
		Currency:        formString(r, "currency"),
		Rate:            rate,
		Method:          formString(r, "method"),
		Reference:       formString(r, "reference"),
		PaidAt:          paidAt,
		ReceiptFilename: filename,
		ReceiptMime:     mime,
	})
	if err != nil {
		if filename != "" {
			_ = os.Remove(filepath.Join(s.uploadsDir, filename))
		}
		s.redirectWith(w, r, "/importaciones/"+importID,
			"No se pudo registrar el pago: "+fieldErrorText(err), "err")
		return
	}
	s.redirectWith(w, r, backPath(r, "/importaciones/"+importID), "Pago a proveedor registrado.", "ok")
}

// supplierPaymentReceiptUpload adjunta o reemplaza el comprobante de un pago.
func (s *Server) supplierPaymentReceiptUpload(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("id")
	payment, err := s.svc.Store().GetSupplierPayment(r.Context(), paymentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "no se pudo cargar el pago", http.StatusInternalServerError)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+1<<20)
	if err := r.ParseMultipartForm(maxImageBytes + 1<<20); err != nil {
		s.redirectWith(w, r, "/importaciones/"+payment.ImportID,
			"El comprobante supera el límite de 5 MB.", "err")
		return
	}
	file, header, err := r.FormFile("receipt")
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+payment.ImportID,
			"Selecciona una imagen del comprobante.", "err")
		return
	}
	file.Close()

	filename, mime, err := s.savePaymentReceipt(header)
	if err != nil {
		s.redirectWith(w, r, "/importaciones/"+payment.ImportID, err.Error(), "err")
		return
	}
	oldFilename, err := s.svc.UpdateSupplierPaymentReceipt(r.Context(), paymentID, filename, mime)
	if err != nil {
		_ = os.Remove(filepath.Join(s.uploadsDir, filename))
		s.redirectWith(w, r, "/importaciones/"+payment.ImportID,
			"No se pudo guardar el comprobante.", "err")
		return
	}
	if strings.HasPrefix(oldFilename, "pay_") {
		_ = os.Remove(filepath.Join(s.uploadsDir, oldFilename))
	}
	s.redirectWith(w, r, "/importaciones/"+payment.ImportID, "Comprobante actualizado.", "ok")
}

// supplierPaymentReceipt sirve el comprobante con permiso de compras.
func (s *Server) supplierPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	payment, err := s.svc.Store().GetSupplierPayment(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !safePaymentFilename.MatchString(payment.ReceiptFilename) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.uploadsDir, payment.ReceiptFilename))
}

// supplierReconcile marca como pagadas varias facturas históricas.
func (s *Server) supplierReconcile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulario inválido", http.StatusBadRequest)
		return
	}
	paidAt, err := parseDate(formString(r, "paid_at"))
	if err != nil {
		s.redirectWith(w, r, backPath(r, "/libro-contable"), "La fecha no es válida.", "err")
		return
	}
	count, err := s.svc.ReconcileSupplierPayments(r.Context(), r.Form["imports"], paidAt, formString(r, "method"))
	if err != nil {
		s.redirectWith(w, r, backPath(r, "/libro-contable"),
			"No se pudieron conciliar las facturas: "+fieldErrorText(err), "err")
		return
	}
	if count == 0 {
		s.redirectWith(w, r, backPath(r, "/libro-contable"),
			"No había facturas pendientes de conciliar en la selección.", "err")
		return
	}
	s.redirectWith(w, r, backPath(r, "/libro-contable"),
		"Facturas conciliadas como pagadas: "+strconv.Itoa(count)+".", "ok")
}

func (s *Server) savePaymentReceipt(fh *multipart.FileHeader) (string, string, error) {
	data, mimeType, err := s.readUpload(fh)
	if err != nil {
		return "", "", err
	}
	filename, err := s.writeUploadPrefixed(data, mimeType, "pay_")
	if err != nil {
		return "", "", err
	}
	return filename, mimeType, nil
}
