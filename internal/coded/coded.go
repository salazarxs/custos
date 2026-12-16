// Package coded define errores con un código estable para que la interfaz pueda traducirlos.
package coded

// Error lleva el mensaje en español, su código y los valores que aparecen en él.
type Error struct {
	Code   string
	Msg    string
	Params map[string]any
}

func New(code, msg string) *Error { return &Error{Code: code, Msg: msg} }

func (e *Error) Error() string { return e.Msg }
