package platforms

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xeonmusic/config"
	state "xeonmusic/internal/core/models"
)

func TestRabbitRequestURL(t *testing.T) {
	got, err := rabbitRequestURL(
		"https://rabbitapi.zone.id",
		"/api/song",
		"url",
		"https://www.youtube.com/watch?v=abc123",
		"key",
		"secret value",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "https://rabbitapi.zone.id/api/song?") {
		t.Fatalf("request URL = %q", got)
	}
	if !strings.Contains(got, "url=https%3A%2F%2Fwww.youtube.com%2Fwatch%3Fv%3Dabc123") ||
		!strings.Contains(got, "key=secret+value") {
		t.Fatalf("request URL query was not encoded: %q", got)
	}
}

func TestDecodeRabbitAPITrack(t *testing.T) {
	got, err := decodeRabbitAPITrack([]byte(`{"response":{"result":{"title":"Licensed track","duration":"184","thumbnail":"https://img.example/thumb.jpg","mp3":"https://cdn.example/track.mp3"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Licensed track" || got.mediaURL() != "https://cdn.example/track.mp3" || rabbitDuration(got.Duration) != 184 {
		t.Fatalf("decoded track = %#v", got)
	}
}

func TestRabbitAPIGetAndYouTubeDownload(t *testing.T) {
	oldURL, oldKey, oldKeyParam := config.RabbitAPIURL, config.RabbitAPIKey, config.RabbitAPIKeyParam
	defer func() {
		config.RabbitAPIURL, config.RabbitAPIKey, config.RabbitAPIKeyParam = oldURL, oldKey, oldKeyParam
	}()

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "test-secret" {
			http.Error(w, "missing API key", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/play":
			if r.URL.Query().Get("q") != "licensed query" {
				http.Error(w, "missing query", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"response":{"result":{"title":"Licensed result","duration":120,"url":"`+server.URL+`/result.mp3"}}}`)
		case "/api/song":
			if r.URL.Query().Get("url") != "https://www.youtube.com/watch?v=abc123" {
				http.Error(w, "missing YouTube URL", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"response":{"result":{"title":"Authorized audio","audio":"`+server.URL+`/audio.mp3"}}}`)
		case "/audio.mp3":
			_, _ = w.Write([]byte("test mp3 bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config.RabbitAPIURL = server.URL
	config.RabbitAPIKey = "test-secret"
	config.RabbitAPIKeyParam = "token"

	platform := &RabbitAPIPlatform{}
	tracks, err := platform.Get("licensed query", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].Title != "Licensed result" || tracks[0].Source != PlatformRabbitAPI {
		t.Fatalf("tracks = %#v", tracks)
	}

	// The separate YouTube flow resolves metadata as usual, then asks Rabbit for
	// its audio URL before handing the downloaded file to the existing player.
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tempDir := t.TempDir()
	if err := os.Chdir(tempDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Chdir(oldDir)
	}()
	if err := os.MkdirAll("downloads", 0755); err != nil {
		t.Fatal(err)
	}

	track := &state.Track{
		ID:     "youtube_test",
		URL:    "https://www.youtube.com/watch?v=abc123",
		Source: PlatformYouTube,
	}
	path, err := platform.Download(context.Background(), track, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "test mp3 bytes" {
		t.Fatalf("downloaded bytes = %q", got)
	}
}
