-- 0010_simplify_auth.sql — autenticación mínima.
-- Se retiran 2FA, códigos de recuperación, bloqueo por intentos y cambio
-- obligatorio de contraseña. Se conservan usuarios, sesiones y CSRF.

DROP TABLE IF EXISTS recovery_codes;
DROP TABLE IF EXISTS login_attempts;

ALTER TABLE sessions DROP COLUMN totp_ok;

ALTER TABLE users DROP COLUMN must_change_password;
ALTER TABLE users DROP COLUMN totp_secret;
ALTER TABLE users DROP COLUMN totp_enabled;
ALTER TABLE users DROP COLUMN totp_last_counter;
ALTER TABLE users DROP COLUMN failed_attempts;
ALTER TABLE users DROP COLUMN locked_until;
