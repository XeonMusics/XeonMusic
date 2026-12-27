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

package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type RuntimeSetting struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Secret      bool   `json:"secret"`
	CanClear    bool   `json:"can_clear"`
	Value       string `json:"value,omitempty"`
	Configured  bool   `json:"configured"`
	Overridden  bool   `json:"overridden"`
}

type runtimeSettingDefinition struct {
	key         string
	label       string
	description string
	secret      bool
}

var runtimeSettingDefinitions = []runtimeSettingDefinition{
	{"API_ID", "Telegram API ID", "Telegram application ID.", false},
	{"API_HASH", "Telegram API hash", "Telegram application secret.", true},
	{"BOT_TOKEN", "Bot token", "Primary Telegram bot token.", true},
	{"LOGGER_ID", "Log chat ID", "Telegram chat ID for startup and error logs; 0 disables log messages.", false},
	{"OWNER_ID", "Owner user ID", "Telegram user ID that owns the dashboard and bot.", false},
	{"DISABLE_COLOUR", "Disable button colors", "Disable colored inline button styles.", false},
	{"FALLEN_API_URL", "Fallen API URL", "Base URL for the Fallen API integration.", false},
	{"FALLEN_API_KEY", "Fallen API key", "Optional API key for the Fallen API integration.", true},
	{"DEFAULT_LANG", "Default language", "Default bot language: en, hi, ar, or tr.", false},
	{"DURATION_LIMIT", "Duration limit", "Maximum track duration in seconds.", false},
	{"LEAVE_ON_DEMOTED", "Leave when demoted", "Leave the chat when the bot loses administrator rights.", false},
	{"QUEUE_LIMIT", "Queue limit", "Maximum tracks in a chat queue.", false},
	{"SUPPORT_CHAT", "Support chat", "Support chat URL or username.", false},
	{"SUPPORT_CHANNEL", "Support channel", "Support channel URL or username.", false},
	{"COOKIES_LINK", "YouTube cookie links", "Optional space-separated Batbin links containing Netscape cookies.", true},
	{"DASHBOARD_USERNAME", "Dashboard username", "Username used to sign in to the dashboard.", false},
	{"DASHBOARD_PASSWORD", "Dashboard password", "Password used to sign in to the dashboard.", true},
	{"SET_CMDS", "Set bot commands", "Register the bot command list with Telegram.", false},
	{"MAX_AUTH_USERS", "Maximum authorized users", "Maximum authorized users per chat.", false},
	{"MAX_PLAYLISTS_LIMIT", "Maximum playlists", "Maximum playlists per user.", false},
	{"MAX_PLAYLIST_TRACKS", "Maximum tracks per playlist", "Maximum tracks in a playlist.", false},
	{"START_IMAGES", "Start images", "Optional image URLs for /start, separated by spaces or commas.", false},
	{"PING_IMG_URL", "Ping image URL", "Image URL used by the ping command.", false},
}

func RuntimeSettings(overrides map[string]string) []RuntimeSetting {
	current := runtimeValues()
	settings := make([]RuntimeSetting, 0, len(runtimeSettingDefinitions))
	for _, definition := range runtimeSettingDefinitions {
		value, overridden := overrides[definition.key]
		if !overridden {
			value = current[definition.key]
		}
		setting := RuntimeSetting{
			Key:         definition.key,
			Label:       definition.label,
			Description: definition.description,
			Secret:      definition.secret,
			CanClear:    definition.key == "FALLEN_API_KEY" || definition.key == "COOKIES_LINK",
			Configured:  value != "",
			Overridden:  overridden,
		}
		if !definition.secret {
			setting.Value = value
		}
		settings = append(settings, setting)
	}
	return settings
}

func IsRuntimeSetting(key string) bool {
	for _, definition := range runtimeSettingDefinitions {
		if definition.key == key {
			return true
		}
	}
	return false
}

func ApplyRuntimeOverrides(overrides map[string]string) error {
	validated := make(map[string]string, len(overrides))
	for key, value := range overrides {
		canonical, err := ValidateRuntimeOverride(key, value)
		if err != nil {
			return fmt.Errorf("invalid stored runtime setting %s: %w", key, err)
		}
		validated[key] = canonical
	}

	for key, value := range validated {
		switch key {
		case "API_ID":
			parsed, _ := strconv.ParseInt(value, 10, 32)
			APIID = int32(parsed)
		case "API_HASH":
			APIHash = value
		case "BOT_TOKEN":
			Token = value
		case "LOGGER_ID":
			LoggerID, _ = strconv.ParseInt(value, 10, 64)
		case "OWNER_ID":
			OwnerID, _ = strconv.ParseInt(value, 10, 64)
		case "DISABLE_COLOUR":
			DisableColour, _ = strconv.ParseBool(value)
		case "FALLEN_API_URL":
			FallenAPIURL = value
		case "FALLEN_API_KEY":
			FallenAPIKey = value
		case "DEFAULT_LANG":
			DefaultLang = value
		case "DURATION_LIMIT":
			DurationLimit, _ = strconv.Atoi(value)
		case "LEAVE_ON_DEMOTED":
			LeaveOnDemoted, _ = strconv.ParseBool(value)
		case "QUEUE_LIMIT":
			QueueLimit, _ = strconv.Atoi(value)
		case "SUPPORT_CHAT":
			SupportChat = value
		case "SUPPORT_CHANNEL":
			SupportChannel = value
		case "COOKIES_LINK":
			CookiesLink = value
		case "DASHBOARD_USERNAME":
			DashboardUsername = value
		case "DASHBOARD_PASSWORD":
			DashboardPassword = value
		case "SET_CMDS":
			SetCmds, _ = strconv.ParseBool(value)
		case "MAX_AUTH_USERS":
			MaxAuthUsers, _ = strconv.Atoi(value)
		case "MAX_PLAYLISTS_LIMIT":
			MaxPlaylistsPerUser, _ = strconv.Atoi(value)
		case "MAX_PLAYLIST_TRACKS":
			MaxTracksPerPlaylist, _ = strconv.Atoi(value)
		case "START_IMAGES":
			StartImages = parseStringList(value)
		case "PING_IMG_URL":
			PingImage = value
		default:
			return fmt.Errorf("setting %s is not dashboard-editable", key)
		}
	}
	return validateConfig()
}

func ValidateRuntimeOverride(key, rawValue string) (string, error) {
	value := strings.TrimSpace(rawValue)
	if len(value) > 4096 {
		return "", errors.New("value must not exceed 4096 characters")
	}
	switch key {
	case "API_ID":
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n <= 0 {
			return "", errors.New("enter a positive integer")
		}
		return strconv.FormatInt(n, 10), nil
	case "API_HASH", "BOT_TOKEN":
		if value == "" {
			return "", errors.New("value cannot be empty")
		}
		return value, nil
	case "LOGGER_ID":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return "", errors.New("enter a valid Telegram chat ID")
		}
		return strconv.FormatInt(n, 10), nil
	case "OWNER_ID":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n <= 0 {
			return "", errors.New("enter a positive Telegram user ID")
		}
		return strconv.FormatInt(n, 10), nil
	case "DISABLE_COLOUR", "LEAVE_ON_DEMOTED", "SET_CMDS":
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return "", errors.New("enter true or false")
		}
		return strconv.FormatBool(parsed), nil
	case "DURATION_LIMIT":
		return validatePositiveInteger(value, 86400)
	case "QUEUE_LIMIT":
		return validatePositiveInteger(value, 1000)
	case "MAX_AUTH_USERS":
		return validatePositiveInteger(value, 10000)
	case "MAX_PLAYLISTS_LIMIT":
		return validatePositiveInteger(value, 1000)
	case "MAX_PLAYLIST_TRACKS":
		return validatePositiveInteger(value, 1000)
	case "DEFAULT_LANG":
		switch strings.ToLower(value) {
		case "en", "hi", "ar", "tr":
			return strings.ToLower(value), nil
		default:
			return "", errors.New("choose en, hi, ar, or tr")
		}
	case "FALLEN_API_URL", "PING_IMG_URL":
		if value == "" {
			return "", errors.New("value cannot be empty")
		}
		parsed, err := url.ParseRequestURI(value)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return "", errors.New("enter a valid HTTP or HTTPS URL")
		}
		return value, nil
	case "FALLEN_API_KEY", "COOKIES_LINK":
		return value, nil
	case "SUPPORT_CHAT", "SUPPORT_CHANNEL":
		return value, nil
	case "DASHBOARD_USERNAME", "DASHBOARD_PASSWORD":
		if value == "" {
			return "", errors.New("value cannot be empty")
		}
		return value, nil
	case "START_IMAGES":
		images := parseStringList(value)
		if len(images) == 0 {
			return "", errors.New("enter at least one image URL")
		}
		return strings.Join(images, " "), nil
	default:
		return "", errors.New("key is not dashboard-editable")
	}
}

func validatePositiveInteger(value string, max int) (string, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 || n > max {
		return "", fmt.Errorf("enter an integer from 1 to %d", max)
	}
	return strconv.Itoa(n), nil
}

func runtimeValues() map[string]string {
	return map[string]string{
		"API_ID":              strconv.FormatInt(int64(APIID), 10),
		"API_HASH":            APIHash,
		"BOT_TOKEN":           Token,
		"LOGGER_ID":           strconv.FormatInt(LoggerID, 10),
		"OWNER_ID":            strconv.FormatInt(OwnerID, 10),
		"DISABLE_COLOUR":      strconv.FormatBool(DisableColour),
		"FALLEN_API_URL":      FallenAPIURL,
		"FALLEN_API_KEY":      FallenAPIKey,
		"DEFAULT_LANG":        DefaultLang,
		"DURATION_LIMIT":      strconv.Itoa(DurationLimit),
		"LEAVE_ON_DEMOTED":    strconv.FormatBool(LeaveOnDemoted),
		"QUEUE_LIMIT":         strconv.Itoa(QueueLimit),
		"SUPPORT_CHAT":        SupportChat,
		"SUPPORT_CHANNEL":     SupportChannel,
		"COOKIES_LINK":        CookiesLink,
		"DASHBOARD_USERNAME":  DashboardUsername,
		"DASHBOARD_PASSWORD":  DashboardPassword,
		"SET_CMDS":            strconv.FormatBool(SetCmds),
		"MAX_AUTH_USERS":      strconv.Itoa(MaxAuthUsers),
		"MAX_PLAYLISTS_LIMIT": strconv.Itoa(MaxPlaylistsPerUser),
		"MAX_PLAYLIST_TRACKS": strconv.Itoa(MaxTracksPerPlaylist),
		"START_IMAGES":        strings.Join(StartImages, " "),
		"PING_IMG_URL":        PingImage,
	}
}

func parseStringList(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	})
}
