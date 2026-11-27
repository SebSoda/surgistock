-- 0012_customer_snapshot.sql — datos de contacto del solicitante en el documento.
--
-- El documento debe conservar cómo estaba el cliente al emitirse. Antes solo
-- guardaba nombre, RIF y dirección; ahora también tipo, teléfono y correo para
-- que la cotización o factura impresa sea completa aunque el cliente cambie.

ALTER TABLE documents ADD COLUMN customer_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN customer_phone TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN customer_email TEXT NOT NULL DEFAULT '';
