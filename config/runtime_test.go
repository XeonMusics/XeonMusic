package config

import (
	"strings"
	"testing"
)

func TestValidateRuntimeOverride(t *testing.T) {
	tests := []struct {
		key   string
		value string
		want  string
		valid bool
	}{
		{key: "API_ID", value: "12345", want: "12345", valid: true},
		{key: "LOGGER_ID", value: "-100123456", want: "-100123456", valid: true},
		{key: "DISABLE_COLOUR", value: "TRUE", want: "true", valid: true},
		{key: "DEFAULT_LANG", value: "HI", want: "hi", valid: true},
		{key: "QUEUE_LIMIT", value: "0", valid: false},
		{key: "BOT_TOKEN", value: "", valid: false},
		{key: "STRING_SESSIONS", value: "session", valid: false},
		{key: "MONGO_DB_URI", value: "mongodb://example", valid: false},
		{key: "DASHBOARD_MASTER_KEY", value: "secret", valid: false},
	}

	for _, test := range tests {
		t.Run(test.key+"_"+strings.ReplaceAll(test.value, " ", "_"), func(t *testing.T) {
			got, err := ValidateRuntimeOverride(test.key, test.value)
			if (err == nil) != test.valid {
				t.Fatalf("ValidateRuntimeOverride(%q, %q) error = %v, valid %t", test.key, test.value, err, test.valid)
			}
			if err == nil && got != test.want {
				t.Fatalf("ValidateRuntimeOverride(%q, %q) = %q, want %q", test.key, test.value, got, test.want)
			}
		})
	}
}

func TestRuntimeSettingsMaskSecretsAndExcludeSession(t *testing.T) {
	settings := RuntimeSettings(map[string]string{
		"BOT_TOKEN": "private-token",
		"LOGGER_ID": "-100123",
	})
	var token, logger RuntimeSetting
	for _, setting := range settings {
		switch setting.Key {
		case "BOT_TOKEN":
			token = setting
		case "LOGGER_ID":
			logger = setting
		case "STRING_SESSIONS", "MONGO_DB_URI", "DASHBOARD_MASTER_KEY":
			t.Fatalf("bootstrap secret %q must not be editable", setting.Key)
		}
	}
	if !token.Secret || !token.Overridden || !token.Configured || token.Value != "" {
		t.Fatalf("bot token was not masked: %#v", token)
	}
	if logger.Secret || logger.Value != "-100123" || !logger.Overridden {
		t.Fatalf("non-secret value was not presented: %#v", logger)
	}
}

func TestBootstrapValidationDefersDashboardManagedValues(t *testing.T) {
	oldMongoURI, oldSessions := MongoURI, StringSessions
	oldAPIID, oldAPIHash, oldToken := APIID, APIHash, Token
	defer func() {
		MongoURI, StringSessions = oldMongoURI, oldSessions
		APIID, APIHash, Token = oldAPIID, oldAPIHash, oldToken
	}()

	MongoURI = "mongodb://localhost/test"
	StringSessions = []string{"bootstrap-session"}
	APIID, APIHash, Token = 0, "", ""

	if err := validateBootstrapConfig(); err != nil {
		t.Fatalf("bootstrap config should allow dashboard-managed bot credentials: %v", err)
	}
	if err := validateConfig(); err == nil {
		t.Fatal("bot credentials must still be validated after dashboard overrides are applied")
	}
}
