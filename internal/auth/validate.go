package auth

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"custos/internal/coded"
)

// Los mensajes van directo a la interfaz, por eso están en español.
var (
	ErrInvalidUsername = coded.New("invalid_username", "El usuario debe tener entre 3 y 32 caracteres: letras minúsculas, números, punto, guion y guion bajo")
	ErrInvalidPassword = coded.New("invalid_password", "La contraseña debe tener entre 8 y 128 caracteres")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)

// NormalizeUsername recorta y pasa a minúsculas, y valida el resultado.
func NormalizeUsername(s string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(s))
	if !usernamePattern.MatchString(name) {
		return "", ErrInvalidUsername
	}
	return name, nil
}

// ValidatePassword exige entre 8 y 128 caracteres.
func ValidatePassword(s string) error {
	if n := utf8.RuneCountInString(s); n < 8 || n > 128 {
		return ErrInvalidPassword
	}
	return nil
}
