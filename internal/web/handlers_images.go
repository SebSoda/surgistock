package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"surgistock/internal/store"
)

// maxImageBytes límite de tamaño por imagen (5 MB).
const maxImageBytes = 5 << 20

// allowedImageMime mapea el tipo de contenido real (detectado por sniffing)
// a la extensión que se asignará al archivo guardado.
var allowedImageMime = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// safeFilename solo acepta los nombres que genera este propio servidor.
var safeFilename = regexp.MustCompile(`^img_[0-9a-f]+\.(jpg|png|webp|gif)$`)

// safePaymentFilename valida los comprobantes de pago a proveedores.
var safePaymentFilename = regexp.MustCompile(`^pay_[0-9a-f]+\.(jpg|png|webp|gif)$`)

// serveUploads entrega los archivos del directorio de subidas. El nombre está
// validado por expresión regular: no hay path traversal posible.
func (s *Server) serveUploads(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !safeFilename.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(s.uploadsDir, name))
}

// readUpload valida el tamaño y el contenido real de un archivo subido y
// devuelve sus bytes junto con el MIME detectado por sniffing (nunca por
// extensión ni por el header del cliente).
func (s *Server) readUpload(fh *multipart.FileHeader) ([]byte, string, error) {
	if fh.Size > maxImageBytes {
		return nil, "", fmt.Errorf("la imagen supera el límite de 5 MB")
	}
	src, err := fh.Open()
	if err != nil {
		return nil, "", fmt.Errorf("no se pudo leer el archivo")
	}
	defer src.Close()

	data, err := io.ReadAll(io.LimitReader(src, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("no se pudo leer el archivo")
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("el archivo está vacío")
	}
	if int64(len(data)) > maxImageBytes {
		return nil, "", fmt.Errorf("la imagen supera el límite de 5 MB")
	}
	mimeType := http.DetectContentType(data[:min(512, len(data))])
	if _, ok := allowedImageMime[mimeType]; !ok {
		return nil, "", fmt.Errorf("formato no admitido (solo JPG, PNG, WebP o GIF)")
	}
	return data, mimeType, nil
}

// writeUpload persiste los bytes en el directorio de subidas con un nombre
// generado en servidor y la extensión derivada del MIME real.
func (s *Server) writeUpload(data []byte, mimeType string) (string, error) {
	return s.writeUploadPrefixed(data, mimeType, "img_")
}

// writeUploadPrefixed permite reutilizar el almacenamiento para otros
// comprobantes (por ejemplo, pagos a proveedores con prefijo pay_).
func (s *Server) writeUploadPrefixed(data []byte, mimeType, prefix string) (string, error) {
	ext, ok := allowedImageMime[mimeType]
	if !ok {
		return "", fmt.Errorf("formato no admitido (solo JPG, PNG, WebP o GIF)")
	}
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("no se pudo generar el nombre del archivo")
	}
	filename := prefix + hex.EncodeToString(buf) + ext

	if err := os.MkdirAll(s.uploadsDir, 0o755); err != nil {
		return "", fmt.Errorf("no se pudo preparar el directorio de subidas")
	}
	if err := os.WriteFile(filepath.Join(s.uploadsDir, filename), data, 0o644); err != nil {
		return "", fmt.Errorf("no se pudo guardar el archivo")
	}
	return filename, nil
}

// saveUploadedFile valida, limita y escribe el binario en el directorio de
// subidas con un nombre generado en servidor. Devuelve el nombre final y el
// MIME real detectado.
func (s *Server) saveUploadedFile(fh *multipart.FileHeader) (string, string, error) {
	data, mimeType, err := s.readUpload(fh)
	if err != nil {
		return "", "", err
	}
	filename, err := s.writeUpload(data, mimeType)
	if err != nil {
		return "", "", err
	}
	return filename, mimeType, nil
}

func (s *Server) imageUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+1<<16)
	if err := r.ParseMultipartForm(maxImageBytes + 1<<16); err != nil {
		s.redirectWith(w, r, "/productos/"+id, "El archivo es demasiado grande (máx. 5 MB).", "err")
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		s.redirectWith(w, r, "/productos/"+id, "Selecciona un archivo de imagen.", "err")
		return
	}
	file.Close()

	filename, _, err := s.saveUploadedFile(header)
	if err != nil {
		s.redirectWith(w, r, "/productos/"+id, err.Error(), "err")
		return
	}

	if _, err := s.svc.AddProductImage(r.Context(), id, filename); err != nil {
		// El binario quedó huérfano: se limpia.
		_ = os.Remove(filepath.Join(s.uploadsDir, filename))
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.redirectWith(w, r, "/productos/"+id, err.Error(), "err")
		return
	}
	s.redirectWith(w, r, "/productos/"+id, "Imagen agregada al producto.", "ok")
}

// imageSetPrimary convierte una imagen anexada en la foto de perfil del
// producto, que es la que aparece en el catálogo y en el encabezado de la ficha.
func (s *Server) imageSetPrimary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	imageID := r.PathValue("imgId")
	if err := s.svc.SetPrimaryImage(r.Context(), id, imageID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.redirectWith(w, r, "/productos/"+id, "No se pudo cambiar la foto de perfil.", "err")
		return
	}
	s.redirectWith(w, r, "/productos/"+id, "Foto de perfil actualizada.", "ok")
}

func (s *Server) imageDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	imageID := r.PathValue("imgId")

	filename, err := s.svc.DeleteImage(r.Context(), id, imageID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.redirectWith(w, r, "/productos/"+id, "No se pudo eliminar la imagen.", "err")
		return
	}
	if strings.HasPrefix(filename, "img_") {
		_ = os.Remove(filepath.Join(s.uploadsDir, filename))
	}
	s.redirectWith(w, r, "/productos/"+id, "Imagen eliminada.", "ok")
}
