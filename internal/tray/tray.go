package tray

import (
	"errors"

	"tubbyfish.com/link/internal/status"
)

type Controller interface {
	Snapshot() status.Snapshot
	Subscribe() <-chan struct{}
	Done() <-chan struct{}
	Open()
	Login()
	Logout()
	Quit()
}

var ErrUnavailable = errors.New("tray not available in this build")

func accountLabel(s status.Snapshot) string {
	if s.Email != "" {
		return s.Email
	}
	return s.AccountID
}

func texts(s status.Snapshot) (line, tip string) {
	switch s.State {
	case status.Online:
		line = "Online"
	case status.Standby:
		line = "Online (TubbyFish is idle)"
	case status.Connecting:
		line = "Connecting…"
	case status.LoginPending:

		line = "Finish signing in in your browser"
	case status.SignedOut:
		line = "Signed out"
	case status.WaitingKeys:
		line = "Waiting for your TubbyFish instance"
	case status.Unauthorized:
		line = "Sign-in expired — sign in again"
	case status.HostKeyProblem:
		line = "Server key changed — sign in again"
	default:
		line = "Problem: " + s.Detail
	}
	return line, "TubbyFish Link — " + line
}
