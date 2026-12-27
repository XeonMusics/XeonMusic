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
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"xeonmusic/internal/database"
	"xeonmusic/internal/utils"
)

type boardView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	BotID       int64     `json:"bot_id"`
	BotUsername string    `json:"bot_username"`
	HasCookies  bool      `json:"has_cookies"`
	GroupCount  int       `json:"group_count,omitempty"`
	AddGroupURL string    `json:"add_group_url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type groupView struct {
	ChatID   int64  `json:"chat_id"`
	Title    string `json:"title"`
	Username string `json:"username,omitempty"`
	Type     string `json:"type"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Enabled  bool   `json:"enabled"`
	Position int    `json:"position"`
	AddedAt  string `json:"added_at"`
}

func (s *Server) listBoards(w http.ResponseWriter, r *http.Request) {
	ownerID := ownerFromContext(r.Context())
	boards, err := database.ListManagedBoards(ownerID)
	if err != nil {
		writeInternalError(w, "list boards", err)
		return
	}
	views := make([]boardView, 0, len(boards))
	for _, board := range boards {
		groups, err := database.ListManagedGroups(ownerID, board.ID)
		if err != nil {
			writeInternalError(w, "list board groups", err)
			return
		}
		views = append(views, s.toBoardView(&board, len(groups)))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) createBoard(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := readJSON(w, r, 16<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide a board name and Telegram bot token")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Token = strings.TrimSpace(input.Token)
	if input.Name == "" || len(input.Name) > 80 || input.Token == "" || len(input.Token) > 256 {
		writeError(w, http.StatusBadRequest, "board name must be 1–80 characters and the bot token must be valid")
		return
	}

	bot := newTelegramBot(input.Token, s.httpClient)
	info, err := bot.getMe(r.Context())
	if err != nil {
		utils.Log.Warnf("dashboard: rejected invalid bot token: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not validate that bot token")
		return
	}
	if !info.IsBot || info.ID <= 0 || info.Username == "" {
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not validate that bot token")
		return
	}
	if info.ID == s.primaryBotID {
		writeError(w, http.StatusConflict, "the primary 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓 bot cannot be added as a second bot board")
		return
	}

	ownerID := ownerFromContext(r.Context())
	existing, err := database.ListManagedBoards(ownerID)
	if err != nil {
		writeInternalError(w, "check existing boards", err)
		return
	}
	for _, board := range existing {
		if board.BotID == info.ID {
			writeError(w, http.StatusConflict, "this Telegram bot already has a board")
			return
		}
	}

	encryptedToken, err := encryptSecret(s.encryptionKey, []byte(input.Token))
	if err != nil {
		writeInternalError(w, "encrypt bot token", err)
		return
	}
	boardID, err := randomToken(18)
	if err != nil {
		writeInternalError(w, "create board ID", err)
		return
	}
	now := time.Now().UTC()
	board := &database.ManagedBoard{
		ID:                boardID,
		OwnerID:           ownerID,
		Name:              input.Name,
		BotID:             info.ID,
		BotUsername:       info.Username,
		EncryptedBotToken: encryptedToken,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := database.CreateManagedBoard(board); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			writeError(w, http.StatusConflict, "this Telegram bot already has a board")
			return
		}
		writeInternalError(w, "create board", err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toBoardView(board, 0))
}

func (s *Server) getBoard(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	groups, err := database.ListManagedGroups(board.OwnerID, board.ID)
	if err != nil {
		writeInternalError(w, "list board groups", err)
		return
	}
	writeJSON(w, http.StatusOK, s.toBoardView(board, len(groups)))
}

func (s *Server) renameBoard(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, 4<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide a valid board name")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 80 {
		writeError(w, http.StatusBadRequest, "board name must be 1–80 characters")
		return
	}
	if err := database.RenameManagedBoard(board.OwnerID, board.ID, input.Name); err != nil {
		if errors.Is(err, database.ErrManagedBoardNotFound) {
			writeError(w, http.StatusNotFound, "board not found")
			return
		}
		writeInternalError(w, "rename board", err)
		return
	}
	board.Name = input.Name
	board.UpdatedAt = time.Now().UTC()
	writeJSON(w, http.StatusOK, s.toBoardView(board, 0))
}

func (s *Server) replaceBotToken(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, 4<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide a valid Telegram bot token")
		return
	}
	input.Token = strings.TrimSpace(input.Token)
	if input.Token == "" || len(input.Token) > 256 {
		writeError(w, http.StatusBadRequest, "provide a valid Telegram bot token")
		return
	}
	bot := newTelegramBot(input.Token, s.httpClient)
	info, err := bot.getMe(r.Context())
	if err != nil {
		utils.Log.Warnf("dashboard: rejected replacement bot token: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not validate that bot token")
		return
	}
	if !info.IsBot || info.ID != board.BotID || info.Username == "" {
		writeError(w, http.StatusConflict, "the replacement token must belong to this board's same Telegram bot")
		return
	}
	encryptedToken, err := encryptSecret(s.encryptionKey, []byte(input.Token))
	if err != nil {
		writeInternalError(w, "encrypt replacement bot token", err)
		return
	}
	if err := database.UpdateManagedBoardToken(board.OwnerID, board.ID, info.ID, info.Username, encryptedToken); err != nil {
		if errors.Is(err, database.ErrManagedBoardNotFound) {
			writeError(w, http.StatusNotFound, "board not found")
			return
		}
		writeInternalError(w, "save replacement bot token", err)
		return
	}
	board.BotUsername = info.Username
	writeJSON(w, http.StatusOK, s.toBoardView(board, 0))
}

func (s *Server) deleteBoard(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	s.cancelBoardJobs(board.ID)
	if err := database.DeleteManagedBoard(board.OwnerID, board.ID); err != nil {
		if errors.Is(err, database.ErrManagedBoardNotFound) {
			writeError(w, http.StatusNotFound, "board not found")
			return
		}
		writeInternalError(w, "delete board", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	groups, err := database.ListManagedGroups(board.OwnerID, board.ID)
	if err != nil {
		writeInternalError(w, "list groups", err)
		return
	}
	views := make([]groupView, 0, len(groups))
	for _, group := range groups {
		views = append(views, toGroupView(&group))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) addGroup(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		ChatRef string `json:"chat_ref"`
	}
	if err := readJSON(w, r, 4<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide a Telegram group ID or @username")
		return
	}
	input.ChatRef = strings.TrimSpace(input.ChatRef)
	if input.ChatRef == "" || len(input.ChatRef) > 128 {
		writeError(w, http.StatusBadRequest, "provide a valid Telegram group ID or @username")
		return
	}

	bot, err := s.botForBoard(board)
	if err != nil {
		writeInternalError(w, "decrypt board bot token", err)
		return
	}
	chat, err := bot.getChat(r.Context(), input.ChatRef)
	if err != nil {
		utils.Log.Warnf("dashboard: failed to resolve group for board %s: %v", board.ID, err)
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not find that group; add the bot first and check the ID")
		return
	}
	if chat.ID >= 0 || (chat.Type != "group" && chat.Type != "supergroup") {
		writeError(w, http.StatusUnprocessableEntity, "only Telegram groups and supergroups can be connected")
		return
	}
	member, err := bot.getChatMember(r.Context(), chat.ID, board.BotID)
	if err != nil {
		utils.Log.Warnf("dashboard: failed to verify bot in group %d: %v", chat.ID, err)
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not verify that the board bot is in the group")
		return
	}
	if err := validateCanSend(member); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	groups, err := database.ListManagedGroups(board.OwnerID, board.ID)
	if err != nil {
		writeInternalError(w, "read groups before adding", err)
		return
	}
	group := &database.ManagedGroup{
		BoardID:   board.ID,
		OwnerID:   board.OwnerID,
		ChatID:    chat.ID,
		Title:     chat.Title,
		Username:  chat.Username,
		Type:      chat.Type,
		Enabled:   true,
		Position:  len(groups),
		AddedAt:   time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := database.AddManagedGroup(group); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			writeError(w, http.StatusConflict, "this group is already connected to the board")
			return
		}
		writeInternalError(w, "add group", err)
		return
	}
	writeJSON(w, http.StatusCreated, toGroupView(group))
}

func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	chatID, err := parseChatID(r.PathValue("chatID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var input struct {
		Label    *string `json:"label"`
		Category *string `json:"category"`
		Enabled  *bool   `json:"enabled"`
		Position *int    `json:"position"`
	}
	if err := readJSON(w, r, 4<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide valid group settings")
		return
	}
	group, err := database.GetManagedGroup(board.OwnerID, board.ID, chatID)
	if err != nil {
		if errors.Is(err, database.ErrManagedGroupNotFound) {
			writeError(w, http.StatusNotFound, "group not found on this board")
			return
		}
		writeInternalError(w, "get group before update", err)
		return
	}
	if input.Label != nil {
		group.Label = strings.TrimSpace(*input.Label)
		if len(group.Label) > 80 {
			writeError(w, http.StatusBadRequest, "group label must be at most 80 characters")
			return
		}
	}
	if input.Category != nil {
		group.Category = strings.TrimSpace(*input.Category)
		if len(group.Category) > 40 {
			writeError(w, http.StatusBadRequest, "group category must be at most 40 characters")
			return
		}
	}
	if input.Enabled != nil {
		group.Enabled = *input.Enabled
	}
	if input.Position != nil {
		if *input.Position < 0 || *input.Position > 10000 {
			writeError(w, http.StatusBadRequest, "group position is out of range")
			return
		}
		group.Position = *input.Position
	}
	if err := database.UpdateManagedGroup(group); err != nil {
		writeInternalError(w, "update group", err)
		return
	}
	writeJSON(w, http.StatusOK, toGroupView(group))
}

func (s *Server) refreshGroup(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	chatID, err := parseChatID(r.PathValue("chatID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	group, err := database.GetManagedGroup(board.OwnerID, board.ID, chatID)
	if err != nil {
		if errors.Is(err, database.ErrManagedGroupNotFound) {
			writeError(w, http.StatusNotFound, "group not found on this board")
			return
		}
		writeInternalError(w, "get group before refresh", err)
		return
	}
	bot, err := s.botForBoard(board)
	if err != nil {
		writeInternalError(w, "decrypt board bot token", err)
		return
	}
	chat, err := bot.getChat(r.Context(), strconvFormatInt(chatID))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not refresh this group")
		return
	}
	if chat.ID != chatID || (chat.Type != "group" && chat.Type != "supergroup") {
		writeError(w, http.StatusUnprocessableEntity, "this Telegram chat is no longer a group")
		return
	}
	member, err := bot.getChatMember(r.Context(), chatID, board.BotID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Telegram could not verify the board bot in this group")
		return
	}
	if err := validateCanSend(member); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	group.Title = chat.Title
	group.Username = chat.Username
	group.Type = chat.Type
	if err := database.UpdateManagedGroup(group); err != nil {
		writeInternalError(w, "save refreshed group", err)
		return
	}
	writeJSON(w, http.StatusOK, toGroupView(group))
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	chatID, err := parseChatID(r.PathValue("chatID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := database.DeleteManagedGroup(board.OwnerID, board.ID, chatID); err != nil {
		if errors.Is(err, database.ErrManagedGroupNotFound) {
			writeError(w, http.StatusNotFound, "group not found on this board")
			return
		}
		writeInternalError(w, "delete group", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) boardFromRequest(w http.ResponseWriter, r *http.Request) (*database.ManagedBoard, bool) {
	boardID := r.PathValue("boardID")
	if len(boardID) < 16 || len(boardID) > 64 || !isSafeID(boardID) {
		writeError(w, http.StatusNotFound, "board not found")
		return nil, false
	}
	board, err := database.GetManagedBoard(ownerFromContext(r.Context()), boardID)
	if err != nil {
		if errors.Is(err, database.ErrManagedBoardNotFound) {
			writeError(w, http.StatusNotFound, "board not found")
			return nil, false
		}
		writeInternalError(w, "load board", err)
		return nil, false
	}
	return board, true
}

func (s *Server) botForBoard(board *database.ManagedBoard) (*telegramBot, error) {
	token, err := decryptSecret(s.encryptionKey, board.EncryptedBotToken)
	if err != nil {
		return nil, err
	}
	return newTelegramBot(string(token), s.httpClient), nil
}

func (s *Server) toBoardView(board *database.ManagedBoard, groupCount int) boardView {
	return boardView{
		ID:          board.ID,
		Name:        board.Name,
		BotID:       board.BotID,
		BotUsername: board.BotUsername,
		HasCookies:  len(board.EncryptedCookies) > 0,
		GroupCount:  groupCount,
		AddGroupURL: "https://t.me/" + board.BotUsername + "?startgroup=true",
		CreatedAt:   board.CreatedAt,
		UpdatedAt:   board.UpdatedAt,
	}
}

func toGroupView(group *database.ManagedGroup) groupView {
	return groupView{
		ChatID:   group.ChatID,
		Title:    group.Title,
		Username: group.Username,
		Type:     group.Type,
		Label:    group.Label,
		Category: group.Category,
		Enabled:  group.Enabled,
		Position: group.Position,
		AddedAt:  group.AddedAt.Format(time.RFC3339),
	}
}

func ownerFromContext(ctx context.Context) int64 {
	userID, _ := ctx.Value(ownerContextKey{}).(int64)
	return userID
}

type ownerContextKey struct{}

func contextWithOwner(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, ownerContextKey{}, userID)
}

func strconvFormatInt(value int64) string {
	return strconv.FormatInt(value, 10)
}

func isSafeID(value string) bool {
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') &&
			(char < '0' || char > '9') && char != '_' && char != '-' {
			return false
		}
	}
	return true
}
