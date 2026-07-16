package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Version = 1

type Workspace struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Write bool   `json:"write"`
	Exec  bool   `json:"exec"`
}

type Pairing struct {
	ID           string     `json:"id"`
	WorkspaceIDs []string   `json:"workspaceIds"`
	TokenHash    string     `json:"tokenHash"`
	CreatedAt    time.Time  `json:"createdAt"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
}

type File struct {
	Version    int         `json:"version"`
	Hostname   string      `json:"hostname"`
	Workspaces []Workspace `json:"workspaces"`
	Pairings   []Pairing   `json:"pairings"`
}

type PairCode struct {
	Version  int    `json:"version"`
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
}

type Store struct {
	dir  string
	path string
}

func DefaultStore() (*Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return NewStore(filepath.Join(dir, "nodus-desktop")), nil
}

func NewStore(dir string) *Store {
	return &Store{dir: dir, path: filepath.Join(dir, "config.json")}
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) Load() (File, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return File{Version: Version}, nil
	}
	if err != nil {
		return File{}, err
	}
	var cfg File
	if err := json.Unmarshal(data, &cfg); err != nil {
		return File{}, fmt.Errorf("decode config: %w", err)
	}
	if cfg.Version != Version {
		return File{}, fmt.Errorf("unsupported config version %d", cfg.Version)
	}
	return cfg, nil
}

func (s *Store) Update(fn func(*File) error) error {
	cfg, err := s.Load()
	if err != nil {
		return err
	}
	if err := fn(&cfg); err != nil {
		return err
	}
	return s.save(cfg)
}

func (s *Store) save(cfg File) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceFile(tmpName, s.path)
}

func (f File) Workspace(id string) (Workspace, bool) {
	for _, workspace := range f.Workspaces {
		if workspace.ID == id {
			return workspace, true
		}
	}
	return Workspace{}, false
}

func (f File) PairingForToken(token string) (Pairing, bool) {
	hash := HashToken(token)
	for _, pairing := range f.Pairings {
		if pairing.TokenHash == hash && pairing.RevokedAt == nil {
			return pairing, true
		}
	}
	return Pairing{}, false
}

func NewID(prefix string) (string, error) {
	raw := make([]byte, 9)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

func NewToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func EncodePairCode(code PairCode) (string, error) {
	data, err := json.Marshal(code)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func DecodePairCode(value string) (PairCode, error) {
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return PairCode{}, fmt.Errorf("invalid pair code: %w", err)
	}
	var code PairCode
	if err := json.Unmarshal(data, &code); err != nil {
		return PairCode{}, fmt.Errorf("invalid pair code: %w", err)
	}
	if code.Version != Version || code.Endpoint == "" || code.Token == "" {
		return PairCode{}, errors.New("invalid pair code payload")
	}
	return code, nil
}
