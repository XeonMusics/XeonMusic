package dashboard

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"xeonmusic/internal/database"
	"xeonmusic/internal/utils"
)

const maxRichBroadcastButtons = 8

type TrackView struct {
	Title     string `json:"title"`
	Duration  int    `json:"duration"`
	Requester string `json:"requester"`
}

type ActiveRoomView struct {
	ChatID    int64       `json:"chat_id"`
	ChatTitle string      `json:"chat_title"`
	Playback  string      `json:"playback"`
	Position  int         `json:"position"`
	Current   *TrackView  `json:"current,omitempty"`
	Queue     []TrackView `json:"queue"`
}

type BroadcastButton struct {
	Text  string `json:"text"`
	URL   string `json:"url"`
	Style string `json:"style"`
	Row   int    `json:"row"`
}

type DashboardServices struct {
	ActiveRooms          func() ([]ActiveRoomView, error)
	ChatTitle            func(int64) string
	ChatPermissions      func(int64) (bool, bool, error)
	Playback             func(int64, string) error
	Broadcast            func(string, []BroadcastButton) (int, error)
	ValidateAudioChannel func(int64) error
	DeliverAudio         func(int64, string, string, string) (int64, error)
	ReadRuntimeConfig    func() (map[string][]byte, error)
	SaveRuntimeConfig    func(string, []byte) error
	DeleteRuntimeConfig  func(string) error
	SavePrimaryCookie    func([]byte) error
	ClearPrimaryCookie   func() error
	SaveCookieLinks      func([]byte) error
	ClearCookieLinks     func() error
	RequestRestart       func() error
}

type chatSettingsView struct {
	ChatID                int64              `json:"chat_id"`
	AdminMode             database.AdminMode `json:"admin_mode"`
	PlayModeAdminsOnly    bool               `json:"play_mode_admins_only"`
	ThumbnailsDisabled    bool               `json:"thumbnails_disabled"`
	CommandDelete         bool               `json:"command_delete"`
	CleanMode             bool               `json:"clean_mode"`
	CleanModeDurationMins int                `json:"clean_mode_duration_mins"`
}

type servedChatView struct {
	ChatID          int64  `json:"chat_id"`
	Title           string `json:"title"`
	Active          bool   `json:"active"`
	IsAdmin         *bool  `json:"is_admin,omitempty"`
	CanSendMessages *bool  `json:"can_send_messages,omitempty"`
	PermissionError string `json:"permission_error,omitempty"`
}

func (s *Server) dashboardOverview(w http.ResponseWriter, r *http.Request) {
	if s.services.ActiveRooms == nil {
		writeError(w, http.StatusServiceUnavailable, "music runtime data is unavailable")
		return
	}
	chats, err := database.ServedChats()
	if err != nil {
		writeInternalError(w, "read served chats for dashboard", err)
		return
	}
	users, err := database.ServedUsers()
	if err != nil {
		writeInternalError(w, "read served users for dashboard", err)
		return
	}
	rooms, err := s.services.ActiveRooms()
	if err != nil {
		writeInternalError(w, "read active music rooms", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "online",
		"bot_id":       s.primaryBotID,
		"bot_username": s.primaryBotUsername,
		"uptime":       time.Since(s.startedAt).Round(time.Second).String(),
		"served_chats": len(chats),
		"served_users": len(users),
		"active_chats": len(rooms),
		"active_rooms": rooms,
	})
}

func (s *Server) listChats(w http.ResponseWriter, r *http.Request) {
	if s.services.ActiveRooms == nil {
		writeError(w, http.StatusServiceUnavailable, "music runtime data is unavailable")
		return
	}
	chatIDs, err := database.ServedChats()
	if err != nil {
		writeInternalError(w, "list primary bot chats", err)
		return
	}
	rooms, err := s.services.ActiveRooms()
	if err != nil {
		writeInternalError(w, "read active music rooms", err)
		return
	}
	active := make(map[int64]struct{}, len(rooms))
	for _, room := range rooms {
		active[room.ChatID] = struct{}{}
	}
	chats := make([]servedChatView, 0, len(chatIDs))
	for _, chatID := range chatIDs {
		title := fmt.Sprintf("Chat %d", chatID)
		if s.services.ChatTitle != nil {
			if resolved := strings.TrimSpace(s.services.ChatTitle(chatID)); resolved != "" {
				title = resolved
			}
		}
		_, isActive := active[chatID]
		view := servedChatView{ChatID: chatID, Title: title, Active: isActive}
		if s.services.ChatPermissions == nil {
			view.PermissionError = "Telegram permission status unavailable"
		} else if isAdmin, canSendMessages, err := s.services.ChatPermissions(chatID); err != nil {
			utils.Log.Errorf("dashboard: unable to check permissions for chat %d: %v", chatID, err)
			view.PermissionError = "Telegram permission status unavailable"
		} else {
			view.IsAdmin = &isAdmin
			view.CanSendMessages = &canSendMessages
		}
		chats = append(chats, view)
	}
	writeJSON(w, http.StatusOK, chats)
}

func (s *Server) getChatSettings(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	settings, err := database.GetChatSettings(chatID)
	if err != nil {
		writeInternalError(w, "read primary bot chat settings", err)
		return
	}
	writeJSON(w, http.StatusOK, toChatSettingsView(settings))
}

func (s *Server) updateChatSettings(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		AdminMode             *database.AdminMode `json:"admin_mode"`
		PlayModeAdminsOnly    *bool               `json:"play_mode_admins_only"`
		ThumbnailsDisabled    *bool               `json:"thumbnails_disabled"`
		CommandDelete         *bool               `json:"command_delete"`
		CleanMode             *bool               `json:"clean_mode"`
		CleanModeDurationMins *int                `json:"clean_mode_duration_mins"`
	}
	if err := readJSON(w, r, 8*1024, &input); err != nil {
		writeJSONInputError(w, err, "invalid chat settings")
		return
	}
	if input.AdminMode == nil && input.PlayModeAdminsOnly == nil &&
		input.ThumbnailsDisabled == nil && input.CommandDelete == nil &&
		input.CleanMode == nil && input.CleanModeDurationMins == nil {
		writeError(w, http.StatusBadRequest, "provide at least one setting to update")
		return
	}
	if input.AdminMode != nil && !validAdminMode(*input.AdminMode) {
		writeError(w, http.StatusBadRequest, "admin_mode must be admin, adminauth, or everyone")
		return
	}
	if input.CleanModeDurationMins != nil && !validCleanModeDuration(*input.CleanModeDurationMins) {
		writeError(w, http.StatusBadRequest, "clean_mode_duration_mins must be 5, 15, 30, or 60")
		return
	}
	settings, err := database.GetChatSettings(chatID)
	if err != nil {
		writeInternalError(w, "read primary bot chat settings", err)
		return
	}
	if input.AdminMode != nil {
		settings.AdminMode = *input.AdminMode
	}
	if input.PlayModeAdminsOnly != nil {
		settings.PlayModeAdminsOnly = *input.PlayModeAdminsOnly
	}
	if input.ThumbnailsDisabled != nil {
		settings.ThumbnailsDisabled = *input.ThumbnailsDisabled
	}
	if input.CommandDelete != nil {
		settings.CommandDelete = *input.CommandDelete
	}
	if input.CleanMode != nil {
		settings.CleanMode = *input.CleanMode
	}
	if input.CleanModeDurationMins != nil {
		settings.CleanModeDurationMins = *input.CleanModeDurationMins
	}
	if err := database.UpdateChatSettings(settings); err != nil {
		writeInternalError(w, "update primary bot chat settings", err)
		return
	}
	writeJSON(w, http.StatusOK, toChatSettingsView(settings))
}

func (s *Server) listAuthorizedUsers(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	users, err := database.AuthorizedUsers(chatID)
	if err != nil {
		writeInternalError(w, "list authorized chat users", err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) addAuthorizedUser(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		UserID string `json:"user_id"`
	}
	if err := readJSON(w, r, 4*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide a valid user ID")
		return
	}
	userID, ok := parseUserID(input.UserID)
	if !ok {
		writeError(w, http.StatusBadRequest, "user_id must be a positive Telegram user ID")
		return
	}
	if err := database.Authorize(chatID, userID); err != nil {
		writeInternalError(w, "authorize primary bot chat user", err)
		return
	}
	users, err := database.AuthorizedUsers(chatID)
	if err != nil {
		writeInternalError(w, "read authorized chat users", err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) removeAuthorizedUser(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	userID, ok := positivePathID(w, r, "userID")
	if !ok {
		return
	}
	if err := database.Unauthorize(chatID, userID); err != nil {
		writeInternalError(w, "remove authorized primary bot chat user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listSudoers(w http.ResponseWriter, r *http.Request) {
	users, err := database.Sudoers()
	if err != nil {
		writeInternalError(w, "list primary bot sudoers", err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) addSudoer(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserID string `json:"user_id"`
	}
	if err := readJSON(w, r, 4*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide a valid user ID")
		return
	}
	userID, ok := parseUserID(input.UserID)
	if !ok {
		writeError(w, http.StatusBadRequest, "user_id must be a positive Telegram user ID")
		return
	}
	if err := database.AddSudo(userID); err != nil {
		writeInternalError(w, "add primary bot sudoer", err)
		return
	}
	users, err := database.Sudoers()
	if err != nil {
		writeInternalError(w, "read primary bot sudoers", err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) removeSudoer(w http.ResponseWriter, r *http.Request) {
	userID, ok := positivePathID(w, r, "userID")
	if !ok {
		return
	}
	if err := database.RemoveSudo(userID); err != nil {
		writeInternalError(w, "remove primary bot sudoer", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlPlayback(w http.ResponseWriter, r *http.Request) {
	chatID, ok := s.servedChatFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		Action string `json:"action"`
	}
	if err := readJSON(w, r, 4*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide a playback action")
		return
	}
	switch input.Action {
	case "pause", "resume", "skip", "stop":
	default:
		writeError(w, http.StatusBadRequest, "action must be pause, resume, skip, or stop")
		return
	}
	if s.services.Playback == nil {
		writeError(w, http.StatusServiceUnavailable, "playback controls are unavailable")
		return
	}
	if err := s.services.Playback(chatID, input.Action); err != nil {
		utils.Log.Warnf("dashboard: playback action %s failed for chat %d: %v", input.Action, chatID, err)
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startBroadcast(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Text       string            `json:"text"`
		Buttons    []BroadcastButton `json:"buttons"`
		ButtonText string            `json:"button_text"`
		ButtonURL  string            `json:"button_url"`
	}
	if err := readJSON(w, r, 64*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide a broadcast message")
		return
	}
	input.Text = strings.TrimSpace(input.Text)
	if input.Text == "" || len(input.Text) > 48*1024 {
		writeError(w, http.StatusBadRequest, "rich broadcast text must be non-empty and at most 48 KiB")
		return
	}
	if input.Buttons == nil && (input.ButtonText != "" || input.ButtonURL != "") {
		input.Buttons = []BroadcastButton{{Text: input.ButtonText, URL: input.ButtonURL, Style: "link", Row: 1}}
	}
	buttons, err := validateBroadcastButtons(input.Buttons)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.services.Broadcast == nil {
		writeError(w, http.StatusServiceUnavailable, "broadcasting is unavailable")
		return
	}
	targets, err := s.services.Broadcast(input.Text, buttons)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"target_chats": targets})
}

func validateBroadcastButtons(buttons []BroadcastButton) ([]BroadcastButton, error) {
	if len(buttons) > maxRichBroadcastButtons {
		return nil, fmt.Errorf("a broadcast can have at most %d rich buttons", maxRichBroadcastButtons)
	}
	validated := make([]BroadcastButton, len(buttons))
	for i, button := range buttons {
		button.Text = strings.TrimSpace(button.Text)
		button.URL = strings.TrimSpace(button.URL)
		button.Style = strings.ToLower(strings.TrimSpace(button.Style))
		if button.Style == "" {
			button.Style = "link"
		}
		if button.Text == "" || button.URL == "" {
			return nil, fmt.Errorf("rich button %d needs both a label and URL", i+1)
		}
		if utf8.RuneCountInString(button.Text) > 64 {
			return nil, fmt.Errorf("rich button %d label must be 64 characters or fewer", i+1)
		}
		if len(button.URL) > 2048 {
			return nil, fmt.Errorf("rich button %d URL must be 2048 bytes or fewer", i+1)
		}
		parsed, err := url.ParseRequestURI(button.URL)
		if err != nil || !parsed.IsAbs() || parsed.Hostname() == "" || parsed.User != nil ||
			(parsed.Scheme != "https" && parsed.Scheme != "http") {
			return nil, fmt.Errorf("rich button %d URL must be an absolute http(s) URL", i+1)
		}
		if button.Row < 1 || button.Row > maxRichBroadcastButtons {
			return nil, fmt.Errorf("rich button %d row must be between 1 and %d", i+1, maxRichBroadcastButtons)
		}
		switch button.Style {
		case "link", "primary", "success", "danger":
		default:
			return nil, fmt.Errorf("rich button %d has an unsupported style", i+1)
		}
		validated[i] = button
	}
	return validated, nil
}

func (s *Server) servedChatFromRequest(w http.ResponseWriter, r *http.Request) (int64, bool) {
	chatID, err := strconv.ParseInt(r.PathValue("chatID"), 10, 64)
	if err != nil || chatID == 0 {
		writeError(w, http.StatusBadRequest, "invalid chat ID")
		return 0, false
	}
	chats, err := database.ServedChats()
	if err != nil {
		writeInternalError(w, "check primary bot chat", err)
		return 0, false
	}
	for _, servedChatID := range chats {
		if servedChatID == chatID {
			return chatID, true
		}
	}
	writeError(w, http.StatusNotFound, "chat is not served by this bot")
	return 0, false
}

func positivePathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid Telegram user ID")
		return 0, false
	}
	return id, true
}

func parseUserID(text string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	return id, err == nil && id > 0
}

func toChatSettingsView(settings *database.ChatSettings) chatSettingsView {
	mode := settings.AdminMode
	if mode == "" {
		mode = database.AdminModeAdminAuth
	}
	cleanDuration := settings.CleanModeDurationMins
	if cleanDuration <= 0 {
		cleanDuration = 15
	}
	return chatSettingsView{
		ChatID:                settings.ChatID,
		AdminMode:             mode,
		PlayModeAdminsOnly:    settings.PlayModeAdminsOnly,
		ThumbnailsDisabled:    settings.ThumbnailsDisabled,
		CommandDelete:         settings.CommandDelete,
		CleanMode:             settings.CleanMode,
		CleanModeDurationMins: cleanDuration,
	}
}

func validAdminMode(mode database.AdminMode) bool {
	switch mode {
	case database.AdminModeAdminsOnly, database.AdminModeAdminAuth, database.AdminModeEveryone:
		return true
	default:
		return false
	}
}

func validCleanModeDuration(duration int) bool {
	switch duration {
	case 5, 15, 30, 60:
		return true
	default:
		return false
	}
}
