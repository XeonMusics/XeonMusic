package cookies

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type cookieRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip cookieRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestDashboardCookieUpdateTakesPriorityAndClearRestoresFallback(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	fallbackPath := filepath.Join(cookieDir, "fallback.txt")
	if err := os.WriteFile(fallbackPath, []byte("fallback"), 0o600); err != nil {
		t.Fatal(err)
	}

	first := []byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n")
	if err := SaveDashboardCookie(first); err != nil {
		t.Fatalf("save dashboard cookie: %v", err)
	}
	selected, err := GetRandomCookieFile()
	if err != nil || selected != filepath.Join(cookieDir, dashboardCookieFile) {
		t.Fatalf("selected cookie file = %q, %v; want dashboard upload", selected, err)
	}

	second := []byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tNEW\n")
	if err := SaveDashboardCookie(second); err != nil {
		t.Fatalf("replace dashboard cookie: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(cookieDir, dashboardCookieFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != string(second) {
		t.Fatalf("replacement cookie contents = %q, want latest upload", saved)
	}

	configured, updatedAt, err := DashboardCookieStatus()
	if err != nil || !configured || updatedAt.IsZero() {
		t.Fatalf("dashboard cookie status = (%t, %v, %v)", configured, updatedAt, err)
	}
	if err := ClearDashboardCookie(); err != nil {
		t.Fatalf("clear dashboard cookie: %v", err)
	}
	if configured, _, err := DashboardCookieStatus(); err != nil || configured {
		t.Fatalf("status after clear = (%t, %v)", configured, err)
	}
	selected, err = GetRandomCookieFile()
	if err != nil || selected != fallbackPath {
		t.Fatalf("fallback after clear = %q, %v; want %q", selected, err, fallbackPath)
	}
}

func TestDashboardCookieLinkParsingAndValidation(t *testing.T) {
	tests := []struct {
		value string
		id    string
		url   string
		valid bool
	}{
		{value: "https://batbin.me/clivias", id: "clivias", url: "https://batbin.me/clivias", valid: true},
		{value: "https://www.batbin.me/paste_123", id: "paste_123", url: "https://batbin.me/paste_123", valid: true},
		{value: "https://batbin.me/raw/paste-123", id: "paste-123", url: "https://batbin.me/paste-123", valid: true},
		{value: "paste-123", id: "paste-123", url: "https://batbin.me/paste-123", valid: true},
		{value: "http://batbin.me/paste", valid: false},
		{value: "https://example.com/paste", valid: false},
		{value: "https://batbin.me/a/b", valid: false},
		{value: "https://batbin.me/paste?next=elsewhere", valid: false},
	}
	for _, test := range tests {
		id, normalized, err := parseBatbinCookieLink(test.value)
		if test.valid {
			if err != nil || id != test.id || normalized != test.url {
				t.Errorf("parseBatbinCookieLink(%q) = (%q, %q, %v)", test.value, id, normalized, err)
			}
		} else if err == nil {
			t.Errorf("parseBatbinCookieLink(%q) unexpectedly succeeded", test.value)
		}
	}
	if err := ValidateDashboardCookieLinks([]string{"https://batbin.me/same", "https://www.batbin.me/same"}); err == nil {
		t.Fatal("duplicate normalized Batbin links were accepted")
	}
	if err := ValidateDashboardCookieLinks([]string{"https://batbin.me/a", "https://batbin.me/b"}); err != nil {
		t.Fatalf("valid Batbin links were rejected: %v", err)
	}
}

func TestDownloadCookieFileUsesBatbinRawPasteEndpoint(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	originalClient := client
	client = &http.Client{
		Transport: cookieRoundTripper(func(request *http.Request) (*http.Response, error) {
			if got, want := request.URL.String(), "https://batbin.me/raw/paste-123"; got != want {
				t.Fatalf("request URL = %q, want %q", got, want)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader([]byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n"))),
				Header:     make(http.Header),
				Request:    request,
			}, nil
		}),
	}
	t.Cleanup(func() { client = originalClient })

	if err := downloadCookieFile("https://batbin.me/paste-123", cookieDir); err != nil {
		t.Fatalf("download cookie file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cookieDir, "paste-123.txt")); err != nil {
		t.Fatalf("raw paste was not cached: %v", err)
	}
}

func TestDashboardCookieLinkSettingsAreWriteOnlyAndClearCachedFiles(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	if err := writeDashboardCookieLinks([]string{"https://batbin.me/clivias"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cookieDir, dashboardCookieLinksDir), 0o700); err != nil {
		t.Fatal(err)
	}
	cachedPath := filepath.Join(cookieDir, dashboardCookieLinksDir, "clivias.txt")
	if err := os.WriteFile(cachedPath, []byte("cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	configured, count, updatedAt, err := DashboardCookieLinksStatus()
	if err != nil || !configured || count != 1 || updatedAt.IsZero() {
		t.Fatalf("dashboard link status = (%t, %d, %v, %v)", configured, count, updatedAt, err)
	}
	if err := ClearDashboardCookieLinks(); err != nil {
		t.Fatal(err)
	}
	if configured, count, _, err := DashboardCookieLinksStatus(); err != nil || configured || count != 0 {
		t.Fatalf("dashboard link status after clear = (%t, %d, %v)", configured, count, err)
	}
	if _, err := os.Stat(cachedPath); !os.IsNotExist(err) {
		t.Fatalf("cached remote cookie file remains after clear: %v", err)
	}
}

func TestDashboardRemoteLinksTakePriorityOverFallbackFiles(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	fallback := filepath.Join(cookieDir, "environment.txt")
	if err := os.WriteFile(fallback, []byte("fallback"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cookieDir, dashboardCookieLinksDir), 0o700); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(cookieDir, dashboardCookieLinksDir, "dashboard-link.txt")
	if err := os.WriteFile(remote, []byte("remote"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeDashboardCookieLinks([]string{"https://batbin.me/dashboard-link"}); err != nil {
		t.Fatal(err)
	}
	selected, err := GetRandomCookieFile()
	if err != nil || selected != remote {
		t.Fatalf("selected cookie file = %q, %v; want dashboard remote link", selected, err)
	}
}

func TestGetCookieFilesReturnsAllFilesInPreferenceOrder(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	fallback := filepath.Join(cookieDir, "environment.txt")
	if err := os.WriteFile(fallback, []byte("fallback"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveDashboardCookie([]byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cookieDir, dashboardCookieLinksDir), 0o700); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(cookieDir, dashboardCookieLinksDir, "dashboard-link.txt")
	if err := os.WriteFile(remote, []byte("remote"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeDashboardCookieLinks([]string{"https://batbin.me/dashboard-link"}); err != nil {
		t.Fatal(err)
	}

	files, err := GetCookieFiles()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(cookieDir, dashboardCookieFile),
		remote,
		fallback,
	}
	if len(files) != len(want) {
		t.Fatalf("cookie files = %v, want %v", files, want)
	}
	for index := range want {
		if files[index] != want[index] {
			t.Fatalf("cookie files = %v, want preference order %v", files, want)
		}
	}
}

func TestAvailableCookieFileCount(t *testing.T) {
	originalDir := cookieDir
	cookieDir = t.TempDir()
	t.Cleanup(func() { cookieDir = originalDir })

	count, err := AvailableCookieFileCount()
	if err != nil || count != 0 {
		t.Fatalf("available cookie file count = (%d, %v), want (0, nil)", count, err)
	}

	if err := os.WriteFile(filepath.Join(cookieDir, "local.txt"), []byte("cookies"), 0o600); err != nil {
		t.Fatal(err)
	}
	count, err = AvailableCookieFileCount()
	if err != nil || count != 1 {
		t.Fatalf("available cookie file count = (%d, %v), want (1, nil)", count, err)
	}
}

func TestValidateCookieContents(t *testing.T) {
	valid := []byte("# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n")
	if err := ValidateCookieContents(valid); err != nil {
		t.Fatalf("valid Netscape cookies rejected: %v", err)
	}
	for _, invalid := range [][]byte{
		nil,
		[]byte("# Netscape HTTP Cookie File\n"),
		[]byte(".youtube.com TRUE / TRUE 1893456000 CONSENT YES\n"),
	} {
		if err := ValidateCookieContents(invalid); err == nil {
			t.Errorf("invalid cookie content accepted: %q", invalid)
		}
	}
}
