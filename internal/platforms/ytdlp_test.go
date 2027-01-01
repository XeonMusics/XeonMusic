package platforms

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestRunYtDlpWithCookieFallback(t *testing.T) {
	tests := []struct {
		name          string
		hasCookies    bool
		authFailure   bool
		cancelContext bool
		wantRuns      int
		wantCleanups  int
	}{
		{name: "retries without cookies", hasCookies: true, wantRuns: 2, wantCleanups: 1},
		{name: "runs without cookies when none configured", wantRuns: 1},
		{name: "does not retry authentication failure without another cookie", hasCookies: true, authFailure: true, wantRuns: 1},
		{name: "does not retry after cancellation", hasCookies: true, cancelContext: true, wantRuns: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var runs, cleanups int
			cookieArgs := [][]string(nil)
			if tt.hasCookies {
				cookieArgs = [][]string{{"--cookies", "cookies.txt"}}
			}
			withoutCookies := []string{"--no-cookies"}
			run := func(args []string) (string, string, error) {
				runs++
				if runs == 1 && tt.hasCookies {
					if tt.cancelContext {
						cancel()
					}
					stderr := "first attempt failed"
					if tt.authFailure {
						stderr = "ERROR: Sign in to confirm you're not a bot"
					}
					return "", stderr, errors.New("download failed")
				}
				if !reflect.DeepEqual(args, withoutCookies) {
					t.Fatalf("fallback args = %v, want %v", args, withoutCookies)
				}
				return "downloaded", "", nil
			}

			stdout, stderr, err := runYtDlpWithCookieFallback(
				ctx,
				run,
				func() { cleanups++ },
				cookieArgs,
				withoutCookies,
			)
			if tt.cancelContext {
				if err == nil {
					t.Fatal("expected first-attempt error")
				}
			} else if tt.authFailure {
				if err == nil {
					t.Fatal("expected authentication error")
				}
				if stderr != "ERROR: Sign in to confirm you're not a bot" {
					t.Fatalf("authentication stderr = %q", stderr)
				}
			} else if err != nil {
				t.Fatalf("download fallback returned error: %v", err)
			}
			if got := runs; got != tt.wantRuns {
				t.Errorf("runs = %d, want %d", got, tt.wantRuns)
			}
			if got := cleanups; got != tt.wantCleanups {
				t.Errorf("cleanups = %d, want %d", got, tt.wantCleanups)
			}
			if !tt.cancelContext && !tt.authFailure && stdout != "downloaded" {
				t.Errorf("stdout = %q, want downloaded", stdout)
			}
		})
	}
}

func TestRunYtDlpWithCookieFallbackRetriesAnotherCookieAfterAuthFailure(t *testing.T) {
	withCookies := [][]string{
		{"--cookies", "first.txt"},
		{"--cookies", "second.txt"},
	}
	withoutCookies := []string{"--no-cookies"}
	var runs, cleanups int

	stdout, _, err := runYtDlpWithCookieFallback(
		context.Background(),
		func(args []string) (string, string, error) {
			runs++
			switch runs {
			case 1:
				if !reflect.DeepEqual(args, withCookies[0]) {
					t.Fatalf("first attempt args = %v, want %v", args, withCookies[0])
				}
				return "", "Sign in to confirm you're not a bot", errors.New("authentication failed")
			case 2:
				if !reflect.DeepEqual(args, withCookies[1]) {
					t.Fatalf("second attempt args = %v, want %v", args, withCookies[1])
				}
				return "downloaded", "", nil
			default:
				t.Fatalf("unexpected yt-dlp attempt with args %v", args)
				return "", "", errors.New("unexpected attempt")
			}
		},
		func() { cleanups++ },
		withCookies,
		withoutCookies,
	)
	if err != nil {
		t.Fatalf("alternate cookie retry failed: %v", err)
	}
	if stdout != "downloaded" || runs != 2 || cleanups != 1 {
		t.Fatalf("result = (%q, runs=%d, cleanups=%d), want downloaded with 2 runs and 1 cleanup", stdout, runs, cleanups)
	}
}

func TestCookieAuthenticationFailureNotifiesOnceUntilCookieSuccess(t *testing.T) {
	oldHandler := OnCookieAuthenticationFailure
	oldRejected := cookieAuthRejected
	t.Cleanup(func() {
		OnCookieAuthenticationFailure = oldHandler
		cookieAuthStatusMu.Lock()
		cookieAuthRejected = oldRejected
		cookieAuthStatusMu.Unlock()
	})

	cookieAuthStatusMu.Lock()
	cookieAuthRejected = false
	cookieAuthStatusMu.Unlock()

	notifications := 0
	lastNotificationRun := 0
	runs := 0
	OnCookieAuthenticationFailure = func() {
		notifications++
		lastNotificationRun = runs
	}
	run := func([]string) (string, string, error) {
		runs++
		return "", "Sign in to confirm you're not a bot", errors.New("authentication failed")
	}
	argsWithCookies := [][]string{
		{"--cookies", "first-cookies.txt"},
		{"--cookies", "second-cookies.txt"},
	}
	argsWithoutCookies := []string{"--no-cookies"}
	fail := func() {
		_, _, _ = runYtDlpWithCookieFallback(
			context.Background(),
			run,
			func() {},
			argsWithCookies,
			argsWithoutCookies,
		)
	}

	fail()
	if notifications != 1 {
		t.Fatalf("notifications after rejecting all cookies = %d, want 1", notifications)
	}
	if lastNotificationRun != 2 {
		t.Fatalf("notification followed cookie attempt %d, want final attempt 2", lastNotificationRun)
	}

	fail()
	if notifications != 1 {
		t.Fatalf("notifications after repeated rejection = %d, want 1", notifications)
	}

	_, _, err := runYtDlpWithCookieFallback(
		context.Background(),
		func([]string) (string, string, error) { return "ok", "", nil },
		func() {},
		argsWithCookies,
		argsWithoutCookies,
	)
	if err != nil {
		t.Fatalf("successful cookie request returned error: %v", err)
	}

	fail()
	if notifications != 2 {
		t.Fatalf("notifications after cookie success and rejection = %d, want 2", notifications)
	}
}
