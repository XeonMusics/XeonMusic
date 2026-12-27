package database

import "testing"

func TestDefaultChatSettingsEnableThumbnails(t *testing.T) {
	settings := defaultChatSettings(123)
	if settings.ThumbnailsDisabled {
		t.Fatal("default chat settings should show track thumbnails")
	}
}
