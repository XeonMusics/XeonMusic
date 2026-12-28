package locales

import "testing"

func TestLoadLocales(t *testing.T) {
	if err := Load(); err != nil {
		t.Fatal(err)
	}
}
