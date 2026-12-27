package utils

import "testing"

func TestCleanURLPreservesQuery(t *testing.T) {
	raw := "  https://i.ytimg.com/vi/example/hqdefault.jpg?sqp=abc&rs=def  "
	want := "https://i.ytimg.com/vi/example/hqdefault.jpg?sqp=abc&rs=def"
	if got := CleanURL(raw); got != want {
		t.Fatalf("CleanURL() = %q, want %q", got, want)
	}
}
