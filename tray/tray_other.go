//go:build !darwin && !windows

package tray

// Available indica se há onde pôr o ícone nesta plataforma.
func Available() bool { return false }

func start(State) error { return nil }
func update(State)      {}
func stop()             {}

// HideInstead: ver tray_windows.go.
func HideInstead() bool { return false }

// Hint: ver tray_windows.go.
func Hint(title, text string) {}
