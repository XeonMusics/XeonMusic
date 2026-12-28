package dashboard

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xeonmusic/internal/database"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	server, err := NewServer(42, 99, "primary_music_bot", key, "owner", "correct-horse", DashboardServices{
		ActiveRooms:        func() ([]ActiveRoomView, error) { return []ActiveRoomView{}, nil },
		Broadcast:          func(string, []BroadcastButton) (int, error) { return 2, nil },
		SavePrimaryCookie:  func([]byte) error { return nil },
		ClearPrimaryCookie: func() error { return nil },
		SaveCookieLinks:    func([]byte) error { return nil },
		ClearCookieLinks:   func() error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestDashboardStartsPrimaryBotBroadcast(t *testing.T) {
	server := testServer(t)
	var gotText string
	var gotButtons []BroadcastButton
	server.services.Broadcast = func(text string, buttons []BroadcastButton) (int, error) {
		gotText, gotButtons = text, buttons
		return 2, nil
	}
	request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/broadcasts",
		strings.NewReader(`{"text":"Update for music groups","buttons":[{"text":"Join","url":"https://example.com/join","style":"success","row":1},{"text":"Listen","url":"https://example.com/music","style":"link","row":1},{"text":"More info","url":"https://example.com/info","style":"primary","row":2}]}`))
	request.Host = "dashboard.example"
	request.Header.Set("Origin", "https://dashboard.example")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: makeSession(server.sessionKey, server.ownerID, time.Now().Add(time.Hour)),
	})
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("broadcast status = %d, want %d: %s", response.Code, http.StatusAccepted, response.Body.String())
	}
	var result struct {
		TargetChats int `json:"target_chats"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TargetChats != 2 {
		t.Fatalf("broadcast target count = %d, want 2", result.TargetChats)
	}
	if gotText != "Update for music groups" || len(gotButtons) != 3 {
		t.Fatalf("broadcast payload = (%q, %#v)", gotText, gotButtons)
	}
	if gotButtons[0].Text != "Join" || gotButtons[0].Style != "success" || gotButtons[0].Row != 1 ||
		gotButtons[1].Text != "Listen" || gotButtons[1].URL != "https://example.com/music" || gotButtons[1].Row != 1 ||
		gotButtons[2].Text != "More info" || gotButtons[2].Row != 2 {
		t.Fatalf("broadcast buttons were not forwarded intact: %#v", gotButtons)
	}
}

func TestDashboardAcceptsRichBroadcastMarkupOverLegacyTextLimit(t *testing.T) {
	server := testServer(t)
	text := "<b>" + strings.Repeat("x", 4096) + "</b>"
	var gotText string
	server.services.Broadcast = func(message string, _ []BroadcastButton) (int, error) {
		gotText = message
		return 1, nil
	}
	request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/broadcasts",
		strings.NewReader(`{"text":"`+text+`"}`))
	request.Host = "dashboard.example"
	request.Header.Set("Origin", "https://dashboard.example")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: makeSession(server.sessionKey, server.ownerID, time.Now().Add(time.Hour)),
	})
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("rich broadcast status = %d, want %d: %s", response.Code, http.StatusAccepted, response.Body.String())
	}
	if gotText != text {
		t.Fatalf("rich broadcast text was not forwarded intact")
	}
}

func TestDashboardRejectsInvalidRichBroadcastButtons(t *testing.T) {
	server := testServer(t)
	broadcastCalls := 0
	server.services.Broadcast = func(string, []BroadcastButton) (int, error) {
		broadcastCalls++
		return 2, nil
	}
	validButton := `{"text":"Open","url":"https://example.com","style":"link","row":1}`
	bodies := []string{
		`{"text":"Update","buttons":[{"text":"Open","row":1}]}`,
		`{"text":"Update","buttons":[{"text":"Open","url":"javascript:alert(1)","style":"link","row":1}]}`,
		`{"text":"Update","buttons":[{"text":"Open","url":"https://example.com","style":"link","row":0}]}`,
		`{"text":"Update","buttons":[` + strings.TrimSuffix(strings.Repeat(validButton+",", 9), ",") + `]}`,
	}
	for _, body := range bodies {
		request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/broadcasts", strings.NewReader(body))
		request.Host = "dashboard.example"
		request.Header.Set("Origin", "https://dashboard.example")
		request.Header.Set("X-Forwarded-Proto", "https")
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{
			Name:  sessionCookieName,
			Value: makeSession(server.sessionKey, server.ownerID, time.Now().Add(time.Hour)),
		})
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid button response = %d, want %d: %s", response.Code, http.StatusBadRequest, response.Body.String())
		}
	}
	if broadcastCalls != 0 {
		t.Fatalf("broadcast service called %d times for invalid buttons", broadcastCalls)
	}
}

func TestUsernamePasswordLoginCreatesOwnerSession(t *testing.T) {
	server := testServer(t)
	request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/auth/login",
		strings.NewReader(`{"username":"owner","password":"correct-horse"}`))
	request.Host = "dashboard.example"
	request.Header.Set("Origin", "https://dashboard.example")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}

	var result struct {
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Authenticated {
		t.Fatal("valid credentials did not authenticate")
	}
	var sessionCookie *http.Cookie
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("secure session cookie missing: %#v", response.Result().Cookies())
	}

	me := httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/me", nil)
	me.Host = "dashboard.example"
	me.AddCookie(sessionCookie)
	meResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(meResponse, me)
	if meResponse.Code != http.StatusOK {
		t.Fatalf("authenticated /api/me status = %d, want %d", meResponse.Code, http.StatusOK)
	}
}

func TestDashboardRejectsInvalidCredentialsAndMissingConfiguration(t *testing.T) {
	server := testServer(t)
	request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/auth/login",
		strings.NewReader(`{"username":"owner","password":"wrong"}`))
	request.Host = "dashboard.example"
	request.Header.Set("Origin", "https://dashboard.example")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credentials status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if len(response.Result().Cookies()) != 0 {
		t.Fatalf("invalid credentials set cookies: %#v", response.Result().Cookies())
	}

	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	if _, err := NewServer(42, 99, "primary_music_bot", key, "", "", DashboardServices{}); err == nil {
		t.Fatal("dashboard accepted missing username and password configuration")
	}
}

func TestDashboardRejectsCrossOriginLoginAndUnauthenticatedAPI(t *testing.T) {
	server := testServer(t)
	start := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/auth/login",
		strings.NewReader(`{"username":"owner","password":"correct-horse"}`))
	start.Host = "dashboard.example"
	start.Header.Set("Origin", "https://attacker.example")
	start.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, start)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin login status = %d, want %d", response.Code, http.StatusForbidden)
	}

	dashboard := httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/dashboard", nil)
	dashboard.Host = "dashboard.example"
	dashboardResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(dashboardResponse, dashboard)
	if dashboardResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated dashboard status = %d, want %d", dashboardResponse.Code, http.StatusUnauthorized)
	}

	cookies := httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/cookies", nil)
	cookies.Host = "dashboard.example"
	cookiesResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(cookiesResponse, cookies)
	if cookiesResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated cookie status = %d, want %d", cookiesResponse.Code, http.StatusUnauthorized)
	}

	boards := httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/boards", nil)
	boards.Host = "dashboard.example"
	boardsResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(boardsResponse, boards)
	if boardsResponse.Code != http.StatusNotFound {
		t.Fatalf("legacy board-management endpoint status = %d, want %d", boardsResponse.Code, http.StatusNotFound)
	}
}

func TestDashboardCookieUploadStatusAndClear(t *testing.T) {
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

	server := testServer(t)
	cookieContents := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tprivate-cookie-value\n"
	upload := func(contents string) *http.Request {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		file, err := writer.CreateFormFile("cookie_file", "cookies.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, contents); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "https://dashboard.example/api/cookies", &body)
		request.Host = "dashboard.example"
		request.Header.Set("Origin", "https://dashboard.example")
		request.Header.Set("X-Forwarded-Proto", "https")
		request.Header.Set("Content-Type", writer.FormDataContentType())
		request.AddCookie(&http.Cookie{
			Name:  sessionCookieName,
			Value: makeSession(server.sessionKey, server.ownerID, time.Now().Add(time.Hour)),
		})
		return request
	}

	invalidUpload := httptest.NewRecorder()
	server.Handler().ServeHTTP(invalidUpload, upload("not a Netscape cookie row\n"))
	if invalidUpload.Code != http.StatusBadRequest {
		t.Fatalf("invalid cookie upload status = %d, want %d", invalidUpload.Code, http.StatusBadRequest)
	}

	oversizedUpload := httptest.NewRecorder()
	server.Handler().ServeHTTP(oversizedUpload, upload(strings.Repeat("x", maxCookieFileSize+1)))
	if oversizedUpload.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized cookie upload status = %d, want %d", oversizedUpload.Code, http.StatusRequestEntityTooLarge)
	}

	uploadResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(uploadResponse, upload(cookieContents))
	if uploadResponse.Code != http.StatusOK || strings.Contains(uploadResponse.Body.String(), "private-cookie-value") {
		t.Fatalf("cookie upload response = %d, %q", uploadResponse.Code, uploadResponse.Body.String())
	}
	linksPath := filepath.Join(runtimeDir, "config", "cookies", "dashboard-links.json")
	if err := os.WriteFile(linksPath, []byte(`["https://batbin.me/private-paste-id"]`), 0o600); err != nil {
		t.Fatal(err)
	}

	session := &http.Cookie{
		Name:  sessionCookieName,
		Value: makeSession(server.sessionKey, server.ownerID, time.Now().Add(time.Hour)),
	}
	statusRequest := httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/cookies", nil)
	statusRequest.Host = "dashboard.example"
	statusRequest.AddCookie(session)
	statusResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(statusResponse, statusRequest)
	if statusResponse.Code != http.StatusOK ||
		!strings.Contains(statusResponse.Body.String(), `"has_cookies":true`) ||
		!strings.Contains(statusResponse.Body.String(), `"updated_at":`) ||
		!strings.Contains(statusResponse.Body.String(), `"has_remote_links":true`) ||
		!strings.Contains(statusResponse.Body.String(), `"remote_link_count":1`) ||
		strings.Contains(statusResponse.Body.String(), "private-cookie-value") ||
		strings.Contains(statusResponse.Body.String(), "private-paste-id") {
		t.Fatalf("cookie status response = %d, %q", statusResponse.Code, statusResponse.Body.String())
	}

	clearRequest := httptest.NewRequest(http.MethodDelete, "https://dashboard.example/api/cookies", nil)
	clearRequest.Host = "dashboard.example"
	clearRequest.Header.Set("Origin", "https://dashboard.example")
	clearRequest.Header.Set("X-Forwarded-Proto", "https")
	clearRequest.AddCookie(session)
	clearResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(clearResponse, clearRequest)
	if clearResponse.Code != http.StatusNoContent {
		t.Fatalf("cookie clear status = %d, want %d: %s", clearResponse.Code, http.StatusNoContent, clearResponse.Body.String())
	}
	clearLinksRequest := httptest.NewRequest(http.MethodDelete, "https://dashboard.example/api/cookies/links", nil)
	clearLinksRequest.Host = "dashboard.example"
	clearLinksRequest.Header.Set("Origin", "https://dashboard.example")
	clearLinksRequest.Header.Set("X-Forwarded-Proto", "https")
	clearLinksRequest.AddCookie(session)
	clearLinksResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(clearLinksResponse, clearLinksRequest)
	if clearLinksResponse.Code != http.StatusNoContent {
		t.Fatalf("cookie links clear status = %d, want %d: %s", clearLinksResponse.Code, http.StatusNoContent, clearLinksResponse.Body.String())
	}

	statusRequest = httptest.NewRequest(http.MethodGet, "https://dashboard.example/api/cookies", nil)
	statusRequest.Host = "dashboard.example"
	statusRequest.AddCookie(session)
	statusResponse = httptest.NewRecorder()
	server.Handler().ServeHTTP(statusResponse, statusRequest)
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"has_cookies":false`) {
		t.Fatalf("cleared cookie status response = %d, %q", statusResponse.Code, statusResponse.Body.String())
	}
}

func TestChatSettingsValidation(t *testing.T) {
	for _, mode := range []database.AdminMode{
		database.AdminModeAdminsOnly,
		database.AdminModeAdminAuth,
		database.AdminModeEveryone,
	} {
		if !validAdminMode(mode) {
			t.Errorf("valid admin mode %q was rejected", mode)
		}
	}
	if validAdminMode("unrestricted") {
		t.Fatal("unsupported admin mode was accepted")
	}
	for _, duration := range []int{5, 15, 30, 60} {
		if !validCleanModeDuration(duration) {
			t.Errorf("valid clean duration %d was rejected", duration)
		}
	}
	if validCleanModeDuration(0) || validCleanModeDuration(1440) {
		t.Fatal("unsupported clean duration was accepted")
	}
}

func TestOversizedJSONRequestReturnsPayloadTooLarge(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/example", strings.NewReader(`{"name":"oversized"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	var input struct {
		Name string `json:"name"`
	}
	err := readJSON(response, request, 8, &input)
	if err == nil {
		t.Fatal("oversized request body was accepted")
	}
	writeJSONInputError(response, err, "invalid request")
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestDashboardServesEmbeddedUIAndValidatesCookieFiles(t *testing.T) {
	server := testServer(t)
	page := httptest.NewRecorder()
	server.Handler().ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "/assets/app.js") {
		t.Fatalf("dashboard page status/content = %d, %q", page.Code, page.Body.String())
	}
	if page.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("dashboard page is missing its content security policy")
	}

	script := httptest.NewRecorder()
	server.Handler().ServeHTTP(script, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if script.Code != http.StatusOK ||
		!strings.Contains(script.Body.String(), "Music bot dashboard") ||
		strings.Contains(script.Body.String(), "Add a Telegram bot board") {
		t.Fatalf("embedded application script status/content = %d, %q", script.Code, script.Body.String())
	}

	valid := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1893456000\tCONSENT\tYES\n"
	if err := validateCookieFile(valid); err != nil {
		t.Fatalf("valid cookie file rejected: %v", err)
	}
	if err := validateCookieFile("# Netscape HTTP Cookie File\n"); err == nil {
		t.Fatal("cookie file without cookie rows was accepted")
	}
	if err := validateCookieFile(".youtube.com TRUE / TRUE 1893456000 CONSENT YES\n"); err == nil {
		t.Fatal("non-Netscape cookie row was accepted")
	}
}

func TestEncryptedBoardSecretsAndSessionSignatures(t *testing.T) {
	key := bytes.Repeat([]byte{3}, 32)
	secret := []byte("second-bot-token-and-private-cookie-data")
	encrypted, err := encryptSecret(key, secret)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := decryptSecret(key, encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decrypted, secret) {
		t.Fatalf("decrypted secret = %q, want %q", decrypted, secret)
	}
	encrypted[len(encrypted)-1] ^= 1
	if _, err := decryptSecret(key, encrypted); err == nil {
		t.Fatal("tampered encrypted secret was accepted")
	}

	expires := time.Now().Add(time.Hour)
	session := makeSession(key, 42, expires)
	if userID, ok := parseSession(key, session, time.Now()); !ok || userID != 42 {
		t.Fatalf("valid session parsed as (%d, %t)", userID, ok)
	}
	if _, ok := parseSession(key, session+"x", time.Now()); ok {
		t.Fatal("tampered session was accepted")
	}
	if _, ok := parseSession(key, session, expires.Add(time.Second)); ok {
		t.Fatal("expired session was accepted")
	}
}
