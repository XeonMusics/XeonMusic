package dashboard

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func runtimeConfigTestServer(t *testing.T) (*Server, map[string][]byte, *sync.Mutex, chan struct{}) {
	t.Helper()
	store := make(map[string][]byte)
	mu := &sync.Mutex{}
	restartRequested := make(chan struct{}, 1)
	server, err := NewServer(42, 99, "primary_music_bot",
		base64KeyForTest(t), "owner", "correct-horse", DashboardServices{
			ActiveRooms: func() ([]ActiveRoomView, error) { return []ActiveRoomView{}, nil },
			ReadRuntimeConfig: func() (map[string][]byte, error) {
				mu.Lock()
				defer mu.Unlock()
				out := make(map[string][]byte, len(store))
				for name, value := range store {
					out[name] = append([]byte(nil), value...)
				}
				return out, nil
			},
			SaveRuntimeConfig: func(name string, value []byte) error {
				mu.Lock()
				defer mu.Unlock()
				store[name] = append([]byte(nil), value...)
				return nil
			},
			DeleteRuntimeConfig: func(name string) error {
				mu.Lock()
				defer mu.Unlock()
				delete(store, name)
				return nil
			},
			RequestRestart: func() error {
				restartRequested <- struct{}{}
				return nil
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	return server, store, mu, restartRequested
}

func base64KeyForTest(t *testing.T) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
}

func runtimeConfigRequest(server *Server, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "https://dashboard.example"+path, strings.NewReader(body))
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
	return response
}

func TestRuntimeConfigAPIEncryptsAndMasksSecrets(t *testing.T) {
	server, store, mu, _ := runtimeConfigTestServer(t)

	save := runtimeConfigRequest(server, http.MethodPut, "/api/runtime-config", `{"key":"BOT_TOKEN","value":"never-return-this"}`)
	if save.Code != http.StatusOK {
		t.Fatalf("save status = %d, want %d: %s", save.Code, http.StatusOK, save.Body.String())
	}

	mu.Lock()
	encrypted := append([]byte(nil), store["BOT_TOKEN"]...)
	mu.Unlock()
	if len(encrypted) == 0 || bytes.Contains(encrypted, []byte("never-return-this")) {
		t.Fatal("bot token was not stored as ciphertext")
	}
	plain, err := decryptSecret(server.configKey, encrypted)
	if err != nil || string(plain) != "never-return-this" {
		t.Fatalf("stored bot token could not be decrypted: %v", err)
	}

	list := runtimeConfigRequest(server, http.MethodGet, "/api/runtime-config", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d: %s", list.Code, http.StatusOK, list.Body.String())
	}
	if strings.Contains(list.Body.String(), "never-return-this") || strings.Contains(list.Body.String(), "STRING_SESSIONS") {
		t.Fatal("runtime config response disclosed a secret or session setting")
	}
	var result runtimeConfigResponse
	if err := json.Unmarshal(list.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.RestartPending {
		t.Fatal("saved setting should require restart")
	}
	var tokenFound bool
	for _, setting := range result.Settings {
		if setting.Key == "BOT_TOKEN" {
			tokenFound = true
			if !setting.Secret || !setting.Configured || !setting.Overridden || setting.Value != "" {
				t.Fatalf("bot token should be masked and marked configured: %#v", setting)
			}
		}
	}
	if !tokenFound {
		t.Fatal("bot token setting missing from dashboard response")
	}
}

func TestRuntimeConfigRejectsSessionAndUnauthenticatedChanges(t *testing.T) {
	server, store, mu, _ := runtimeConfigTestServer(t)

	response := runtimeConfigRequest(server, http.MethodPut, "/api/runtime-config", `{"key":"STRING_SESSIONS","value":"private-session"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("session update status = %d, want %d", response.Code, http.StatusBadRequest)
	}

	request := httptest.NewRequest(http.MethodPut, "https://dashboard.example/api/runtime-config",
		strings.NewReader(`{"key":"LOGGER_ID","value":"-100123"}`))
	request.Host = "dashboard.example"
	request.Header.Set("Origin", "https://dashboard.example")
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update status = %d, want %d", response.Code, http.StatusUnauthorized)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(store) != 0 {
		t.Fatalf("rejected changes were persisted: %#v", store)
	}
}

func TestRuntimeConfigRestartRequest(t *testing.T) {
	server, _, _, restartRequested := runtimeConfigTestServer(t)
	server.configRestartPending.Store(true)

	response := runtimeConfigRequest(server, http.MethodPost, "/api/runtime-config/restart", "{}")
	if response.Code != http.StatusAccepted {
		t.Fatalf("restart status = %d, want %d: %s", response.Code, http.StatusAccepted, response.Body.String())
	}

	select {
	case <-restartRequested:
	case <-time.After(2 * time.Second):
		t.Fatal("restart callback was not invoked")
	}
}
