package modules

import (
	"strings"
	"testing"
	"time"

	"xeonmusic/internal/core"
)

func TestDashboardRichBroadcastContentUsesRichButtonRows(t *testing.T) {
	content, err := dashboardRichBroadcastContent("<b>Announcement</b>", []core.BroadcastButton{
		{Text: "Join & listen", URL: "https://example.com/join?a=1&b=2", Style: "success", Row: 1},
		{Text: "More", URL: "https://example.com/more", Style: "link", Row: 1},
		{Text: "Updates", URL: "https://example.com/updates", Style: "primary", Row: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<b>Announcement</b>",
		`<tg-button-row><tg-button type="url" style="success" url="https://example.com/join?a=1&amp;b=2">Join &amp; listen</tg-button><tg-button type="url" url="https://example.com/more">More</tg-button></tg-button-row>`,
		`<tg-button-row><tg-button type="url" style="primary" url="https://example.com/updates">Updates</tg-button></tg-button-row>`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("rich broadcast content missing %q in %q", want, content)
		}
	}
}

func TestDashboardRichBroadcastContentRejectsInvalidButton(t *testing.T) {
	_, err := dashboardRichBroadcastContent("Announcement", []core.BroadcastButton{
		{Text: "Unsafe", URL: "javascript:alert(1)", Style: "success", Row: 1},
	})
	if err == nil {
		t.Fatal("expected invalid rich button URL to be rejected")
	}
}

func TestDashboardBroadcastVariablesEscapeGroupTitle(t *testing.T) {
	now := time.Date(2026, time.December, 27, 20, 39, 0, 0, time.FixedZone("test", 5*60*60+30*60))
	got := dashboardBroadcastVariables("<b>{groupname}</b> {group} {time}", "Music <Group> & Friends", now)
	want := "<b>Music &lt;Group&gt; &amp; Friends</b> Music &lt;Group&gt; &amp; Friends 08:39 PM"
	if got != want {
		t.Fatalf("dashboardBroadcastVariables() = %q, want %q", got, want)
	}
}

func TestNormalizeDashboardBroadcastLineBreaks(t *testing.T) {
	got := normalizeDashboardBroadcastLineBreaks("Title\r\n\r\nBody\nSent")
	want := "Title<br/><br/>Body<br/>Sent"
	if got != want {
		t.Fatalf("normalizeDashboardBroadcastLineBreaks() = %q, want %q", got, want)
	}
}

func TestDashboardBroadcastValidationHTMLHandlesRichOnlyTags(t *testing.T) {
	got := dashboardBroadcastValidationHTML("<h3><mark>Title</mark></h3><br/><sub>line 2</sub>")
	want := "<b><b>Title</b></b>\n<b>line 2</b>"
	if got != want {
		t.Fatalf("dashboardBroadcastValidationHTML() = %q, want %q", got, want)
	}
}
