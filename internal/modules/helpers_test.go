package modules

import (
	"strings"
	"testing"

	"xeonmusic/internal/core"
	state "xeonmusic/internal/core/models"
)

func TestHashPlayCommandMatchesOnlyWholeCommand(t *testing.T) {
	for _, test := range []struct {
		text string
		want bool
	}{
		{text: "#play song name", want: true},
		{text: "  #PLAY song name", want: true},
		{text: "#play", want: true},
		{text: "#player song name", want: false},
		{text: "play song name", want: false},
	} {
		if got := isHashPlayCommand(test.text); got != test.want {
			t.Errorf("isHashPlayCommand(%q) = %t, want %t", test.text, got, test.want)
		}
	}
}

func TestNowPlayingRichContentAddsTrackArtworkAndControls(t *testing.T) {
	track := &state.Track{
		Artwork: "https://example.com/cover.jpg",
		Source:  state.PlatformName("YouTube"),
	}
	content, media := nowPlayingRichContent(
		42,
		core.RoomState{Track: track, Playback: core.PlaybackPlaying},
		track,
		"<b>Track</b>",
		"Pause",
		"Skip",
		"Save",
		"Stop",
		true,
	)

	for _, want := range []string{
		`<img src="tg://photo?id=track_thumbnail"/>`,
		`<tg-button type="callback_data" data="room:42:pause" style="primary">Pause</tg-button>`,
		`<tg-button type="callback_data" data="room:42:skip" style="primary">Skip</tg-button>`,
		`<tg-button type="callback_data" data="pl:addcur:42" style="primary">Save</tg-button>`,
		`<tg-button type="callback_data" data="room:42:stop" style="danger">Stop</tg-button>`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("rich content missing %q", want)
		}
	}
	if strings.Count(content, `<tg-button-row>`) != 1 || strings.Count(content, `<tg-button-row align="center">`) != 1 {
		t.Error("player controls should use a full-width row and a centered stop row")
	}
	if len(media) != 1 || media[0].Id != "track_thumbnail" || media[0].Media.GetType() != "inputMessagePhoto" {
		t.Fatalf("thumbnail media = %#v", media)
	}
}

func TestNowPlayingRichContentUsesResumeAndOmitsUnavailableControls(t *testing.T) {
	track := &state.Track{Source: state.PlatformName("Telegram")}
	content, media := nowPlayingRichContent(
		42,
		core.RoomState{Track: track, Playback: core.PlaybackPaused},
		track,
		"<b>Track</b>",
		"Resume",
		"Skip",
		"Save",
		"Stop",
		false,
	)

	if !strings.Contains(content, `data="room:42:resume" style="success">Resume</tg-button>`) {
		t.Error("paused playback should expose a resume button")
	}
	if strings.Contains(content, `data="room:42:pause"`) {
		t.Error("paused playback should not expose a pause button")
	}
	if strings.Contains(content, "pl:addcur") {
		t.Error("Telegram tracks should not expose add-to-playlist controls")
	}
	if !strings.Contains(content, `data="room:42:skip"`) || !strings.Contains(content, `data="room:42:stop"`) {
		t.Error("player controls should expose skip and stop buttons")
	}
	if strings.Contains(content, "track_thumbnail") || len(media) != 0 {
		t.Error("content without artwork should not include thumbnail media")
	}
}

func TestNowPlayingRichContentRendersLocalizedEmojiInButtons(t *testing.T) {
	track := &state.Track{Source: state.PlatformName("YouTube")}
	content, _ := nowPlayingRichContent(
		42,
		core.RoomState{Track: track, Playback: core.PlaybackPlaying},
		track,
		"<b>Track</b>",
		`<tg-emoji emoji-id="5359543311897998264">⏸️</tg-emoji> Pause`,
		"Skip",
		"Save",
		"Stop",
		false,
	)

	if strings.Contains(content, "tg-emoji") {
		t.Fatal("rich button should not contain unsupported tg-emoji markup")
	}
	if !strings.Contains(content, `>⏸️ Pause</tg-button>`) {
		t.Fatal("rich button should contain the emoji fallback and label")
	}
}

func TestQueuedTrackRichContentUsesRichButtons(t *testing.T) {
	content := queuedTrackRichContent(42, "track-token", "<b>Queued</b>", "Close", "▶️ Play Now")

	for _, want := range []string{
		`<tg-button-row align="center">`,
		`data="close" style="default">Close</tg-button>`,
		`data="qplay:42:track-token" style="primary">▶️ Play Now</tg-button>`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("queued rich content missing %q", want)
		}
	}

	withoutToken := queuedTrackRichContent(42, "", "<b>Queued</b>", "Close", "▶️ Play Now")
	if strings.Contains(withoutToken, "qplay:") {
		t.Error("queued content without a track token should not expose Play Now")
	}
}
