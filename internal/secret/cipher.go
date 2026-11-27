// Package secret cifra secretos en reposo: valores de la tabla settings y
// archivos de respaldo. Usa AES-256-GCM con una clave maestra externa, de modo
// que copiar el archivo .db no basta para leer una API key.
package secret

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// TokenPrefix identifica un valor cifrado dentro de la base de datos.
	TokenPrefix = "enc:v1:"

	fileMagic  = "SGBK1\n"
	chunkSize  = 1 << 20 // 1 MiB por bloque
	maxChunk   = 8 << 20 // límite defensivo al descifrar
	terminator = 0xFFFFFFFF
)

var (
	// ErrNotEncrypted indica que el valor no tiene el prefijo esperado.
	ErrNotEncrypted = errors.New("el valor no está cifrado")
	// ErrNoCipher indica que el servicio no tiene una clave configurada.
	ErrNoCipher = errors.New("cifrado no configurado en el servicio")
)

// Cipher encapsula AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// NewFromKey construye el cifrador a partir de la clave maestra. Acepta:
//   - 64 caracteres hexadecimales (32 bytes),
//   - base64 estándar de 32 bytes (44 caracteres),
//   - cualquier otra frase, de la que se deriva SHA-256.
func NewFromKey(raw string) (*Cipher, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("la clave maestra está vacía")
	}

	var key []byte
	switch {
	case len(raw) == 64 && isHex(raw):
		decoded, err := hex.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("clave maestra hexadecimal inválida: %w", err)
		}
		key = decoded
	case len(raw) == 44 && strings.HasSuffix(raw, "="):
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("clave maestra base64 inválida: %w", err)
		}
		key = decoded
	default:
		sum := sha256.Sum256([]byte(raw))
		key = sum[:]
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("la clave maestra debe representar 32 bytes, se obtuvieron %d", len(key))
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crear cifrador AES: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crear GCM: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// IsEncrypted informa si el valor ya tiene el formato cifrado.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, TokenPrefix)
}

// EncryptString cifra un valor y devuelve enc:v1:<base64>.
func (c *Cipher) EncryptString(plain string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generar nonce: %w", err)
	}
	sealed := c.aead.Seal(nil, nonce, []byte(plain), nil)
	raw := append(append([]byte{}, nonce...), sealed...)
	return TokenPrefix + base64.StdEncoding.EncodeToString(raw), nil
}

// DecryptString descifra un valor con formato enc:v1:<base64>.
func (c *Cipher) DecryptString(token string) (string, error) {
	if !IsEncrypted(token) {
		return "", ErrNotEncrypted
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(token, TokenPrefix))
	if err != nil {
		return "", fmt.Errorf("valor cifrado corrupto: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("valor cifrado incompleto")
	}
	plain, err := c.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", errors.New("no se pudo descifrar: clave maestra incorrecta o dato alterado")
	}
	return string(plain), nil
}

// EncryptFile cifra un archivo por bloques y escribe un pie con el SHA-256 del
// contenido original, de modo que una truncación también se detecta.
func (c *Cipher) EncryptFile(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("abrir origen: %w", err)
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("crear destino: %w", err)
	}
	committed := false
	defer func() {
		_ = dst.Close()
		if !committed {
			_ = os.Remove(dstPath)
		}
	}()

	buf := bufio.NewWriterSize(dst, 64<<10)
	if _, err := buf.WriteString(fileMagic); err != nil {
		return err
	}

	digest := sha256.New()
	chunk := make([]byte, chunkSize)
	var index uint64
	for {
		n, readErr := io.ReadFull(src, chunk)
		if n > 0 {
			if _, err := digest.Write(chunk[:n]); err != nil {
				return err
			}
			if err := c.writeChunk(buf, index, chunk[:n]); err != nil {
				return err
			}
			index++
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			break
		}
		if readErr != nil {
			return fmt.Errorf("leer origen: %w", readErr)
		}
	}

	var head [4]byte
	binary.BigEndian.PutUint32(head[:], terminator)
	if _, err := buf.Write(head[:]); err != nil {
		return err
	}
	if err := c.writeChunk(buf, index, digest.Sum(nil)); err != nil {
		return err
	}
	if err := buf.Flush(); err != nil {
		return err
	}
	if err := dst.Sync(); err != nil {
		return err
	}
	committed = true
	return nil
}

// DecryptFile descifra un archivo generado por EncryptFile y verifica su hash.
func (c *Cipher) DecryptFile(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("abrir respaldo: %w", err)
	}
	defer src.Close()

	reader := bufio.NewReaderSize(src, 64<<10)
	magic := make([]byte, len(fileMagic))
	if _, err := io.ReadFull(reader, magic); err != nil {
		return errors.New("el archivo no es un respaldo válido")
	}
	if string(magic) != fileMagic {
		return errors.New("el archivo no es un respaldo válido")
	}

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("crear destino: %w", err)
	}
	committed := false
	defer func() {
		_ = dst.Close()
		if !committed {
			_ = os.Remove(dstPath)
		}
	}()

	buf := bufio.NewWriterSize(dst, 64<<10)
	digest := sha256.New()
	var index uint64
	for {
		var head [4]byte
		if _, err := io.ReadFull(reader, head[:]); err != nil {
			return fmt.Errorf("respaldo truncado: %w", err)
		}
		size := binary.BigEndian.Uint32(head[:])

		if size == terminator {
			expected, err := c.readChunk(reader, index)
			if err != nil {
				return err
			}
			if len(expected) != sha256.Size || !hmac.Equal(expected, digest.Sum(nil)) {
				return errors.New("el hash del respaldo no coincide: archivo alterado")
			}
			if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
				return errors.New("el respaldo contiene datos sobrantes")
			}
			if err := buf.Flush(); err != nil {
				return err
			}
			if err := dst.Sync(); err != nil {
				return err
			}
			committed = true
			return nil
		}
		if size == 0 || size > maxChunk {
			return errors.New("bloque de respaldo inválido")
		}

		plain, err := c.readChunkPayload(reader, index, int(size))
		if err != nil {
			return err
		}
		if _, err := digest.Write(plain); err != nil {
			return err
		}
		if _, err := buf.Write(plain); err != nil {
			return err
		}
		index++
	}
}

func (c *Cipher) writeChunk(w io.Writer, index uint64, plain []byte) error {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("generar nonce: %w", err)
	}
	sealed := c.aead.Seal(nil, nonce, plain, chunkAAD(index))

	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(nonce)+len(sealed)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	if _, err := w.Write(nonce); err != nil {
		return err
	}
	_, err := w.Write(sealed)
	return err
}

func (c *Cipher) readChunk(r io.Reader, index uint64) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, fmt.Errorf("bloque incompleto: %w", err)
	}
	size := int(binary.BigEndian.Uint32(head[:]))
	return c.readChunkPayload(r, index, size)
}

func (c *Cipher) readChunkPayload(r io.Reader, index uint64, size int) ([]byte, error) {
	if size <= c.aead.NonceSize() || size > maxChunk {
		return nil, errors.New("bloque de respaldo inválido")
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, fmt.Errorf("bloque incompleto: %w", err)
	}
	nonce := raw[:c.aead.NonceSize()]
	plain, err := c.aead.Open(nil, nonce, raw[c.aead.NonceSize():], chunkAAD(index))
	if err != nil {
		return nil, errors.New("no se pudo descifrar el respaldo: clave incorrecta o archivo alterado")
	}
	return plain, nil
}

func chunkAAD(index uint64) []byte {
	var aad [8]byte
	binary.BigEndian.PutUint64(aad[:], index)
	return aad[:]
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
