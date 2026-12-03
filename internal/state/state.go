package state

import (
	"encoding/json"
	"errors"
	"os"

	"tubbyfish.com/link/internal/fsutil"
)

type State struct {
	Token              string `json:"token"`
	DeviceID           string `json:"deviceId"`
	AccountID          string `json:"accountId"`
	Email              string `json:"email,omitempty"`
	URL                string `json:"url,omitempty"`
	LinkURL            string `json:"linkUrl"`
	InstancePubKey     string `json:"instancePubKey"`
	InstanceHostPubKey string `json:"instanceHostPubKey"`
	AccountAPI         string `json:"accountApi,omitempty"`
	SignedInAt         string `json:"signedInAt,omitempty"`
}

func (s *State) SignedIn() bool {
	return s != nil && s.Token != "" && s.LinkURL != ""
}

func (s *State) HasInstanceKeys() bool {
	return s != nil && s.InstancePubKey != "" && s.InstanceHostPubKey != ""
}

func Load(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func Save(path string, s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(b, '\n'), 0o600)
}

func Delete(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
