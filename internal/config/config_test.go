package config

import (
	"testing"
	"time"
)

func TestStoreAndPairCode(t *testing.T) {
	store := NewStore(t.TempDir())
	token, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	err = store.Update(func(cfg *File) error {
		cfg.Hostname = "sandbox"
		cfg.Pairings = append(cfg.Pairings, Pairing{
			ID: "pair_1", WorkspaceIDs: []string{"ws_1"}, TokenHash: HashToken(token), CreatedAt: time.Now(),
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.PairingForToken(token); !ok {
		t.Fatal("active token was not accepted")
	}
	if _, ok := cfg.PairingForToken("wrong"); ok {
		t.Fatal("invalid token was accepted")
	}
	encoded, err := EncodePairCode(PairCode{Version: Version, Endpoint: "http://sandbox:34875/mcp", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePairCode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Token != token || decoded.Endpoint != "http://sandbox:34875/mcp" {
		t.Fatalf("unexpected decoded pair code: %#v", decoded)
	}
}
