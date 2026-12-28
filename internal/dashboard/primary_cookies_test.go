package dashboard

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"xeonmusic/internal/database"
)

func TestRestorePrimaryCookieData(t *testing.T) {
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	runtimeDir := t.TempDir()
	if err := os.Chdir(runtimeDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(workingDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	masterKey := bytes.Repeat([]byte{7}, 32)
	encodedMasterKey := base64.StdEncoding.EncodeToString(masterKey)
	key := deriveKey(masterKey, "board-secrets-v1")
	contents := []byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n")
	encrypted, err := encryptSecret(key, contents)
	if err != nil {
		t.Fatal(err)
	}
	if err := restorePrimaryCookieData(encodedMasterKey, database.PrimaryCookieData{Cookie: encrypted}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("config", "cookies", "dashboard-upload.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, contents) {
		t.Fatalf("restored cookie = %q, want %q", got, contents)
	}
}
