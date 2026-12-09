// Package auth reúne todo lo del acceso al panel: contraseñas, sesiones, validación y límite de intentos.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parámetros mínimos recomendados por OWASP para argon2id (m=19 MiB, t=2, p=1).
// Se eligen a propósito: con los de 64 MiB un login rompería el presupuesto de 50 MB de RSS en una Raspberry Pi.
const (
	argonMemoryKiB = 19 * 1024 // 19456
	argonTime      = 2
	argonThreads   = 1
	argonKeyLen    = 32
	argonSaltLen   = 16

	// Tope de memoria que se acepta al verificar un hash ajeno a estos parámetros.
	argonMaxMemoryKiB = 256 * 1024
)

var b64 = base64.RawStdEncoding

// HashPassword devuelve la contraseña como cadena PHC:
// $argon2id$v=19$m=19456,t=2,p=1$<sal>$<hash>
func HashPassword(pw string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generar la sal: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoryKiB, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword comprueba pw contra una cadena PHC producida por HashPassword.
// Lee los parámetros de la propia cadena y compara en tiempo constante. Una cadena mal formada da false.
func VerifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false
	}
	if time < 1 || threads < 1 || memory > argonMaxMemoryKiB {
		return false
	}

	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}

	got := argon2.IDKey([]byte(pw), salt, time, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(want, got) == 1
}
