-- 0007_auth.sql — identidad, sesiones, 2FA y auditoría atribuible.
-- Roles: socio | doctor | almacen | facturacion.

CREATE TABLE users (
    id                   TEXT PRIMARY KEY,
    username             TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name         TEXT NOT NULL,
    email                TEXT NOT NULL DEFAULT '',
    role                 TEXT NOT NULL CHECK (role IN ('socio', 'doctor', 'almacen', 'facturacion')),
    password_hash        TEXT NOT NULL,
    is_active            INTEGER NOT NULL DEFAULT 1,
    must_change_password INTEGER NOT NULL DEFAULT 0,
    totp_secret          TEXT NOT NULL DEFAULT '',
    totp_enabled         INTEGER NOT NULL DEFAULT 0,
    totp_last_counter    INTEGER NOT NULL DEFAULT 0,
    failed_attempts      INTEGER NOT NULL DEFAULT 0,
    locked_until         TEXT,
    last_login_at        TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);

CREATE INDEX idx_users_role ON users(role, is_active);

-- El id de sesión es el SHA-256 del token que viaja en la cookie: si la base
-- se filtra, los tokens no se pueden reconstruir.
CREATE TABLE sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token   TEXT NOT NULL,
    totp_ok      INTEGER NOT NULL DEFAULT 0,
    ip           TEXT NOT NULL DEFAULT '',
    user_agent   TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    revoked_at   TEXT
);

CREATE INDEX idx_sessions_user ON sessions(user_id, expires_at DESC);

CREATE TABLE recovery_codes (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL,
    used_at    TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_recovery_user ON recovery_codes(user_id, used_at);

CREATE TABLE login_attempts (
    id         TEXT PRIMARY KEY,
    username   TEXT NOT NULL,
    ip         TEXT NOT NULL DEFAULT '',
    success    INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_attempts_username ON login_attempts(username COLLATE NOCASE, created_at DESC);
CREATE INDEX idx_attempts_ip ON login_attempts(ip, created_at DESC);

-- Atribución de auditoría: quién y desde dónde.
ALTER TABLE audit_log ADD COLUMN ip TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_audit_user ON audit_log(user_id, created_at DESC);
CREATE INDEX idx_audit_created ON audit_log(created_at DESC);
