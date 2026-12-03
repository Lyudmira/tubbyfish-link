package keys

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"

	"tubbyfish.com/link/internal/fsutil"
)

type Pair struct {
	PrivPath string
	PubPath  string

	Public string
}

func Ensure(privPath, comment string) (*Pair, error) {
	if p, err := Load(privPath); err == nil {
		return p, nil
	}
	return Generate(privPath, comment)
}

func Load(privPath string) (*Pair, error) {
	b, err := os.ReadFile(privPath)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(b)
	if err != nil {
		return nil, err
	}
	if signer.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, errors.New("key is not ed25519")
	}
	pub := authorizedLine(signer.PublicKey())
	pubPath := privPath + ".pub"
	if cur, err := os.ReadFile(pubPath); err != nil || !strings.HasPrefix(strings.TrimSpace(string(cur)), pub) {
		if err := fsutil.WriteFileAtomic(pubPath, []byte(pub+"\n"), 0o644); err != nil {
			return nil, err
		}
	}
	return &Pair{PrivPath: privPath, PubPath: pubPath, Public: pub}, nil
}

func Generate(privPath, comment string) (*Pair, error) {
	pubRaw, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return nil, err
	}
	sshPub, err := ssh.NewPublicKey(pubRaw)
	if err != nil {
		return nil, err
	}
	pub := authorizedLine(sshPub)
	if err := fsutil.WriteFileAtomic(privPath, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, err
	}
	line := pub
	if comment != "" {
		line += " " + comment
	}
	if err := fsutil.WriteFileAtomic(privPath+".pub", []byte(line+"\n"), 0o644); err != nil {
		return nil, err
	}
	return &Pair{PrivPath: privPath, PubPath: privPath + ".pub", Public: pub}, nil
}

func Normalize(line string) (string, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", errors.New("empty public key")
	}
	if strings.ContainsAny(line, "\r\n") {
		return "", errors.New("public key must be a single line")
	}
	k, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return "", fmt.Errorf("invalid public key: %w", err)
	}
	if len(strings.TrimSpace(string(rest))) != 0 {
		return "", errors.New("more than one public key")
	}
	return authorizedLine(k), nil
}

func authorizedLine(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}
