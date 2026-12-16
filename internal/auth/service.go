package auth

import (
	"context"
	"errors"
	"sync"
	"time"

	"custos/internal/coded"
	"custos/internal/store"
)

// SessionTTL es la duración de una sesión desde que se crea.
const SessionTTL = 30 * 24 * time.Hour

var (
	ErrBadCredentials  = coded.New("bad_credentials", "Usuario o contraseña incorrectos")
	ErrUnauthenticated = coded.New("unauthenticated", "No has iniciado sesión")
)

// dummyHash se verifica cuando el usuario no existe, para que el tiempo de respuesta
// no delate si un usuario existe o no.
var dummyHash = sync.OnceValue(func() string {
	h, _ := HashPassword("contraseña-ficticia")
	return h
})

// Service junta contraseñas, usuarios y sesiones.
type Service struct {
	st  *store.Store
	now func() time.Time
}

func NewService(st *store.Store, now func() time.Time) *Service {
	return &Service{st: st, now: now}
}

// SetupRequired indica si todavía no existe ningún administrador.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.st.UserCount(ctx)
	return n == 0, err
}

// Bootstrap crea el primer usuario sin abrir sesión. Devuelve store.ErrSetupDone si ya existe uno.
func (s *Service) Bootstrap(ctx context.Context, username, password string) error {
	_, err := s.createFirstUser(ctx, username, password)
	return err
}

// Setup crea el primer usuario y abre su sesión.
func (s *Service) Setup(ctx context.Context, username, password string) (string, error) {
	u, err := s.createFirstUser(ctx, username, password)
	if err != nil {
		return "", err
	}
	return s.startSession(ctx, u.ID)
}

// Login abre una sesión. Usuario inexistente, usuario inválido y contraseña incorrecta
// devuelven exactamente el mismo error.
func (s *Service) Login(ctx context.Context, username, password string) (string, error) {
	name, nameErr := NormalizeUsername(username)

	var u store.User
	var lookupErr error
	if nameErr == nil {
		u, lookupErr = s.st.UserByUsername(ctx, name)
	}
	if nameErr != nil || errors.Is(lookupErr, store.ErrNotFound) {
		VerifyPassword(dummyHash(), password)
		return "", ErrBadCredentials
	}
	if lookupErr != nil {
		return "", lookupErr
	}

	if !VerifyPassword(u.PasswordHash, password) {
		return "", ErrBadCredentials
	}
	return s.startSession(ctx, u.ID)
}

// Authenticate devuelve el usuario dueño del token, o ErrUnauthenticated.
func (s *Service) Authenticate(ctx context.Context, token string) (store.User, error) {
	if token == "" {
		return store.User{}, ErrUnauthenticated
	}
	u, err := s.st.UserBySession(ctx, HashToken(token), s.now())
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrUnauthenticated
	}
	return u, err
}

// Logout cierra la sesión del token. Es idempotente.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.st.DeleteSession(ctx, HashToken(token))
}

func (s *Service) createFirstUser(ctx context.Context, username, password string) (store.User, error) {
	name, err := NormalizeUsername(username)
	if err != nil {
		return store.User{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return store.User{}, err
	}
	// Se comprueba antes de calcular el hash para que una llamada tardía no cueste 19 MiB de memoria.
	// La inserción atómica de CreateFirstUser sigue siendo la que decide en una carrera.
	n, err := s.st.UserCount(ctx)
	if err != nil {
		return store.User{}, err
	}
	if n > 0 {
		return store.User{}, store.ErrSetupDone
	}
	hash, err := HashPassword(password)
	if err != nil {
		return store.User{}, err
	}
	return s.st.CreateFirstUser(ctx, name, hash)
}

func (s *Service) startSession(ctx context.Context, userID int64) (string, error) {
	token, hash, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.st.CreateSession(ctx, hash, userID, s.now().Add(SessionTTL)); err != nil {
		return "", err
	}
	return token, nil
}
