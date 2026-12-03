package status

import (
	"tubbyfish.com/link/internal/presence"
	"tubbyfish.com/link/internal/relay"
	"tubbyfish.com/link/internal/rospo"
)

const (
	SignedOut      = "signed-out"
	LoginPending   = "login-pending"
	WaitingKeys    = "waiting-keys"
	Unauthorized   = "unauthorized"
	HostKeyProblem = "host-key-problem"
	Connecting     = "connecting"
	Standby        = "standby"
	Online         = "online"
	Error          = "error"
)

type Snapshot struct {
	Running   bool            `json:"running"`
	Version   string          `json:"version"`
	Pid       int             `json:"pid,omitempty"`
	State     string          `json:"state"`
	Detail    string          `json:"detail,omitempty"`
	SignedIn  bool            `json:"signedIn"`
	AccountID string          `json:"accountId,omitempty"`
	Email     string          `json:"email,omitempty"`
	DeviceID  string          `json:"deviceId,omitempty"`
	LoginCode string          `json:"loginCode,omitempty"`
	LoginURL  string          `json:"loginUrl,omitempty"`
	AppURL    string          `json:"appUrl,omitempty"`
	Awake     bool            `json:"awake"`
	Presence  presence.Status `json:"presence"`
	Relay     relay.Status    `json:"relay"`
	Rospo     rospo.Health    `json:"rospo"`
	DataDir   string          `json:"dataDir,omitempty"`
}
