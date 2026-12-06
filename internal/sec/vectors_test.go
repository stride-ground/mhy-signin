package sec

import (
	"encoding/json"
	"os"
	"testing"
)

func readJSON(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func TestFernetVectors(t *testing.T) {
	var v struct {
		KeyRing   []string `json:"key_ring"`
		Plaintext string   `json:"plaintext"`
		NewToken  string   `json:"new_token_encrypted_with_first_key"`
		OldToken  string   `json:"old_token_encrypted_with_second_key"`
	}
	readJSON(t, "../../testvectors/fernet.json", &v)
	box, err := NewSecretBox(v.KeyRing)
	if err != nil {
		t.Fatal(err)
	}
	for _, encrypted := range []string{EncryptionPrefix + v.NewToken, EncryptionPrefix + v.OldToken} {
		plain, err := box.DecryptSecret(encrypted)
		if err != nil {
			t.Fatal(err)
		}
		if plain != v.Plaintext {
			t.Fatalf("plain mismatch: %q", plain)
		}
	}
	oldOnly, err := NewSecretBox(v.KeyRing[1:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oldOnly.DecryptSecret(EncryptionPrefix + v.NewToken); err == nil {
		t.Fatal("new token unexpectedly decrypted with second key only")
	}
}

func TestPBKDF2Vector(t *testing.T) {
	var v struct{ Password, Encoded string }
	readJSON(t, "../../testvectors/pbkdf2.json", &v)
	if !VerifyPassword(v.Password, v.Encoded) {
		t.Fatal("password vector did not verify")
	}
	if VerifyPassword("wrong", v.Encoded) {
		t.Fatal("wrong password verified")
	}
}
