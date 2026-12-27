package dashboard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidAudioRequestID(t *testing.T) {
	tests := []struct {
		id    string
		valid bool
	}{
		{id: "0123456789abcdef", valid: true},
		{id: "request-id_012345", valid: true},
		{id: "short", valid: false},
		{id: "0123456789abcdef/other", valid: false},
		{id: "0123456789abcdef" + "0123456789abcdef" + "0123456789abcdef" + "0123456789abcdef" + "0", valid: false},
	}
	for _, test := range tests {
		if got := validAudioRequestID(test.id); got != test.valid {
			t.Errorf("validAudioRequestID(%q) = %t, want %t", test.id, got, test.valid)
		}
	}
}

func TestAudioMetadata(t *testing.T) {
	title, performer, err := audioMetadata("", "Artist", "track-name.mp3")
	if err != nil {
		t.Fatal(err)
	}
	if title != "track-name" || performer != "Artist" {
		t.Fatalf("audioMetadata returned (%q, %q)", title, performer)
	}

	if _, _, err := audioMetadata("A title with a\nline break", "", "track.mp3"); err == nil {
		t.Fatal("audioMetadata accepted a control character")
	}
	if _, _, err := audioMetadata(strings.Repeat("x", 65), "", "track.mp3"); err == nil {
		t.Fatal("audioMetadata accepted a title longer than Telegram's limit")
	}
}

func TestIsMP3Data(t *testing.T) {
	if !isMP3Data([]byte{0xff, 0xfb, 0x90, 0x64}) {
		t.Fatal("MPEG audio frame was not recognized")
	}
	if !isMP3Data([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0, 0xff, 0xfb, 0x90, 0x64}) {
		t.Fatal("ID3-tagged MPEG audio frame was not recognized")
	}
	if isMP3Data([]byte("ID3\x04\x00\x00")) {
		t.Fatal("ID3 header without an audio frame was accepted")
	}
	if isMP3Data([]byte("....ftypM4A ")) {
		t.Fatal("non-MP3 media was accepted")
	}
}

func TestValidateMP3File(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tagged.mp3")
	data := append([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 5}, []byte("cover")...)
	data = append(data, 0xff, 0xfb, 0x90, 0x64)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateMP3File(path); err != nil {
		t.Fatalf("valid tagged MP3 rejected: %v", err)
	}

	path = filepath.Join(dir, "not-audio.mp3")
	if err := os.WriteFile(path, []byte("....ftypM4A "), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateMP3File(path); err == nil {
		t.Fatal("non-MP3 media passed file validation")
	}
}
