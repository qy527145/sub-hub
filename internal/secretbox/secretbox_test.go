package secretbox

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSealOpen(t *testing.T) {
	box, err := OpenOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Seal([]byte("password"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "password") {
		t.Fatal("ciphertext contains plaintext")
	}
	plain, err := box.Open(enc)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "password" {
		t.Fatalf("got %q", plain)
	}
}
