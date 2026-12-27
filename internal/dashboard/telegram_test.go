package dashboard

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestTelegramRequestErrorsRedactBotToken(t *testing.T) {
	token := "123456:private-token"
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("connection failed: " + req.URL.String())
	})}
	bot := newTelegramBot(token, client)

	_, err := bot.getMe(context.Background())
	if err == nil {
		t.Fatal("getMe unexpectedly succeeded")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("Telegram error contains bot token: %v", err)
	}
}

func TestBotHTTPClientDoesNotFollowRedirects(t *testing.T) {
	redirects := 0
	client := newBotHTTPClient()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		redirects++
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"https://attacker.example/collect"}},
			Body:       http.NoBody,
			Request:    req,
		}, nil
	})
	bot := newTelegramBot("123456:private-token", client)

	if _, err := bot.getMe(context.Background()); err == nil {
		t.Fatal("redirect response unexpectedly succeeded")
	}
	if redirects != 1 {
		t.Fatalf("Telegram request followed a redirect %d times", redirects-1)
	}
}
