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
		{name: "does not retry without cookies", wantRuns: 1},
		{name: "does not retry authentication failure", hasCookies: true, authFailure: true, wantRuns: 1},
		{name: "does not retry after cancellation", hasCookies: true, cancelContext: true, wantRuns: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var runs, cleanups int
			withCookies := []string{"--cookies", "cookies.txt"}
			withoutCookies := []string{"--no-cookies"}
			run := func(args []string) (string, string, error) {
				runs++
				if runs == 1 {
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
				withCookies,
				withoutCookies,
				tt.hasCookies,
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
			} else if tt.hasCookies && err != nil {
				t.Fatalf("fallback returned error: %v", err)
			}
			if got := runs; got != tt.wantRuns {
				t.Errorf("runs = %d, want %d", got, tt.wantRuns)
			}
			if got := cleanups; got != tt.wantCleanups {
				t.Errorf("cleanups = %d, want %d", got, tt.wantCleanups)
			}
			if tt.hasCookies && !tt.cancelContext && !tt.authFailure && stdout != "downloaded" {
				t.Errorf("stdout = %q, want downloaded", stdout)
			}
		})
	}
}
