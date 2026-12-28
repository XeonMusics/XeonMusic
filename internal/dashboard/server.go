/*
 * ● 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓
 * ○ A high-performance engine for streaming music in Telegram voicechats.
 *
 * Copyright (C) 2026 TheTeamVivek
 *
 * This program is free software: you can redistribute it and/or modify it under the
 * terms of the GNU General Public License as published by the Free Software Foundation,
 * either version 3 of the License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful, but WITHOUT ANY
 * WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A
 * PARTICULAR PURPOSE. See the GNU General Public License for more details.
 *
 */

package dashboard

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"xeonmusic/internal/utils"
)

const (
	sessionCookieName = "xeonmusic_board_session"
)

//go:embed static/*
var staticAssets embed.FS

type Server struct {
	ownerID            int64
	primaryBotID       int64
	primaryBotUsername string
	services           DashboardServices
	username           string
	password           string
	encryptionKey      []byte
	configKey          []byte
	sessionKey         []byte
	httpClient         *http.Client
	mux                *http.ServeMux
	startedAt          time.Time

	broadcastMu          sync.Mutex
	activeJobs           map[string]context.CancelFunc
	configRestartPending atomic.Bool
	restartInProgress    atomic.Bool
}

func NewServer(ownerID, primaryBotID int64, primaryBotUsername, encodedMasterKey, username, password string, services DashboardServices) (*Server, error) {
	if ownerID <= 0 {
		return nil, errors.New("OWNER_ID must be set to enable the web dashboard")
	}
	if primaryBotID <= 0 || strings.TrimSpace(primaryBotUsername) == "" {
		return nil, errors.New("the primary bot identity is unavailable")
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return nil, errors.New("DASHBOARD_USERNAME and DASHBOARD_PASSWORD must be set to enable the web dashboard")
	}
	masterKey, err := decodeMasterKey(encodedMasterKey)
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(staticAssets, "static")
	if err != nil {
		return nil, fmt.Errorf("load dashboard assets: %w", err)
	}

	s := &Server{
		ownerID:            ownerID,
		primaryBotID:       primaryBotID,
		primaryBotUsername: strings.TrimPrefix(primaryBotUsername, "@"),
		services:           services,
		username:           username,
		password:           password,
		encryptionKey:      deriveKey(masterKey, "board-secrets-v1"),
		configKey:          deriveKey(masterKey, "runtime-config-v1"),
		sessionKey:         deriveKey(masterKey, "browser-session-v1"),
		httpClient:         newBotHTTPClient(),
		activeJobs:         make(map[string]context.CancelFunc),
		mux:                http.NewServeMux(),
		startedAt:          time.Now(),
	}
	s.routes(http.FileServer(http.FS(static)))
	return s, nil
}

func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.mux)
}

func (s *Server) routes(assets http.Handler) {
	s.mux.Handle("GET /assets/", http.StripPrefix("/assets/", assets))
	s.mux.HandleFunc("POST /api/auth/login", s.login)
	s.mux.Handle("POST /api/auth/logout", s.requireOwner(http.HandlerFunc(s.logout)))
	s.mux.Handle("GET /api/me", s.requireOwner(http.HandlerFunc(s.me)))
	s.mux.Handle("GET /api/dashboard", s.requireOwner(http.HandlerFunc(s.dashboardOverview)))
	s.mux.Handle("GET /api/chats", s.requireOwner(http.HandlerFunc(s.listChats)))
	s.mux.Handle("GET /api/chats/{chatID}/settings", s.requireOwner(http.HandlerFunc(s.getChatSettings)))
	s.mux.Handle("PATCH /api/chats/{chatID}/settings", s.requireOwner(http.HandlerFunc(s.updateChatSettings)))
	s.mux.Handle("GET /api/chats/{chatID}/authorized-users", s.requireOwner(http.HandlerFunc(s.listAuthorizedUsers)))
	s.mux.Handle("POST /api/chats/{chatID}/authorized-users", s.requireOwner(http.HandlerFunc(s.addAuthorizedUser)))
	s.mux.Handle("DELETE /api/chats/{chatID}/authorized-users/{userID}", s.requireOwner(http.HandlerFunc(s.removeAuthorizedUser)))
	s.mux.Handle("GET /api/sudoers", s.requireOwner(http.HandlerFunc(s.listSudoers)))
	s.mux.Handle("POST /api/sudoers", s.requireOwner(http.HandlerFunc(s.addSudoer)))
	s.mux.Handle("DELETE /api/sudoers/{userID}", s.requireOwner(http.HandlerFunc(s.removeSudoer)))
	s.mux.Handle("POST /api/chats/{chatID}/playback", s.requireOwner(http.HandlerFunc(s.controlPlayback)))
	s.mux.Handle("POST /api/broadcasts", s.requireOwner(http.HandlerFunc(s.startBroadcast)))
	s.mux.Handle("GET /api/cookies", s.requireOwner(http.HandlerFunc(s.getPrimaryCookies)))
	s.mux.Handle("POST /api/cookies", s.requireOwner(http.HandlerFunc(s.savePrimaryCookies)))
	s.mux.Handle("DELETE /api/cookies", s.requireOwner(http.HandlerFunc(s.clearPrimaryCookies)))
	s.mux.Handle("POST /api/cookies/links", s.requireOwner(http.HandlerFunc(s.savePrimaryCookieLinks)))
	s.mux.Handle("DELETE /api/cookies/links", s.requireOwner(http.HandlerFunc(s.clearPrimaryCookieLinks)))
	s.mux.Handle("GET /api/runtime-config", s.requireOwner(http.HandlerFunc(s.getRuntimeConfig)))
	s.mux.Handle("PUT /api/runtime-config", s.requireOwner(http.HandlerFunc(s.saveRuntimeConfig)))
	s.mux.Handle("DELETE /api/runtime-config/{key}", s.requireOwner(http.HandlerFunc(s.resetRuntimeConfig)))
	s.mux.Handle("POST /api/runtime-config/restart", s.requireOwner(http.HandlerFunc(s.restartForRuntimeConfig)))
	s.mux.Handle("GET /api/audio-delivery/channel", s.requireOwner(http.HandlerFunc(s.getAudioDeliveryChannel)))
	s.mux.Handle("PUT /api/audio-delivery/channel", s.requireOwner(http.HandlerFunc(s.saveAudioDeliveryChannel)))
	s.mux.Handle("GET /api/audio-deliveries", s.requireOwner(http.HandlerFunc(s.listAudioDeliveries)))
	s.mux.Handle("POST /api/audio-deliveries", s.requireOwner(http.HandlerFunc(s.uploadAudioDelivery)))
	s.mux.Handle("GET /api/audio-deliveries/{deliveryID}", s.requireOwner(http.HandlerFunc(s.getAudioDelivery)))

	s.mux.HandleFunc("GET /", s.serveDashboard)
}

func (s *Server) requireOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutation(r.Method) && !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sign in with the configured dashboard credentials")
			return
		}
		userID, ok := parseSession(s.sessionKey, cookie.Value, time.Now())
		if !ok || userID != s.ownerID {
			clearCookie(w, r, sessionCookieName)
			writeError(w, http.StatusUnauthorized, "session is invalid or expired")
			return
		}
		next.ServeHTTP(w, r.WithContext(contextWithOwner(r.Context(), userID)))
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
		return
	}
	var credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, 4*1024, &credentials); err != nil {
		writeJSONInputError(w, err, "invalid sign-in request")
		return
	}

	usernameMatch := subtle.ConstantTimeCompare([]byte(credentials.Username), []byte(s.username))
	passwordMatch := subtle.ConstantTimeCompare([]byte(credentials.Password), []byte(s.password))
	if usernameMatch&passwordMatch != 1 {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	setCookie(w, r, sessionCookieName, makeSession(s.sessionKey, s.ownerID, time.Now().Add(sessionLifetime)), sessionLifetime)
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	clearCookie(w, r, sessionCookieName)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":       ownerFromContext(r.Context()),
		"bot_id":        s.primaryBotID,
		"primary_bot":   s.primaryBotUsername,
		"dashboard_url": "/",
	})
}

func (s *Server) serveDashboard(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if r.URL.Path != "/" && r.URL.Path != "/login" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.WriteString(w, dashboardHTML); err != nil {
		utils.Log.Errorf("dashboard: failed to write page: %v", err)
	}
}

const dashboardHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="light dark">
  <title>乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓 · Music Dashboard</title>
  <link rel="stylesheet" href="/assets/style.css">
  <script src="/assets/app.js" defer></script>
</head>
<body>
  <div id="app" aria-live="polite">
    <main class="loading-screen"><span class="spinner"></span><p>Loading your boards…</p></main>
  </div>
</body>
</html>`

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; base-uri 'self'; connect-src 'self'; img-src 'self' data:; "+
				"style-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func SetupRequiredHandler(reason error) http.Handler {
	message := "The music dashboard is not configured. Set DASHBOARD_MASTER_KEY, OWNER_ID, DASHBOARD_USERNAME, and DASHBOARD_PASSWORD, then restart the bot."
	if reason != nil {
		utils.Log.Errorf("managed board dashboard disabled: %v", reason)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>Dashboard setup required</title><body><main><h1>Dashboard setup required</h1><p>"+message+"</p></main></body></html>")
	})
}

func StartingHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta http-equiv=\"refresh\" content=\"5\"><title>Dashboard starting</title><body><main><h1>Dashboard starting</h1><p>The bot is initializing. This page will refresh automatically.</p></main></body></html>")
	})
}

func randomToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" ||
		!strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return parsed.Scheme == scheme
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(lifetime.Seconds()),
	})
}

func clearCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		utils.Log.Errorf("dashboard: failed to write JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeInternalError(w http.ResponseWriter, operation string, err error) {
	utils.Log.Errorf("dashboard: %s: %v", operation, err)
	writeError(w, http.StatusInternalServerError, "the server could not complete the request")
}

func isMutation(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, destination any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("content type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return errors.New("request must contain a single JSON value")
		}
		return err
	}
	return nil
}

func writeJSONInputError(w http.ResponseWriter, err error, message string) {
	var limitErr *http.MaxBytesError
	if errors.As(err, &limitErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return
	}
	writeError(w, http.StatusBadRequest, message)
}

func parseChatID(text string) (int64, error) {
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id >= 0 {
		return 0, errors.New("invalid group ID")
	}
	return id, nil
}
