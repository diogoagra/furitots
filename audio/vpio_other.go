//go:build !darwin

package audio

import "errors"

const vpAvailable = false

type vpUnit struct{}

func startVP(*Engine, string, string) (*vpUnit, error) {
	return nil, errors.New("cancelamento de eco do sistema só existe no macOS")
}

func (*vpUnit) stop() {}

func currentRoute(string, string) (audioRoute, micState) { return audioRoute{}, micState{} }

func MicrophoneMode() string { return "" }

func ShowMicrophoneModes() {}
