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
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"

	"xeonmusic/internal/database"
	"xeonmusic/internal/utils"
)

const (
	maxBroadcastGroups = 500
	broadcastSendDelay = 350 * time.Millisecond
)

type broadcastView struct {
	ID        string                             `json:"id"`
	Text      string                             `json:"text"`
	Total     int                                `json:"total"`
	Completed int                                `json:"completed"`
	Succeeded int                                `json:"succeeded"`
	Failed    []database.ManagedBroadcastFailure `json:"failures"`
	Status    string                             `json:"status"`
	CreatedAt time.Time                          `json:"created_at"`
	UpdatedAt time.Time                          `json:"updated_at"`
	EndedAt   time.Time                          `json:"ended_at,omitempty"`
}

func (s *Server) createBroadcast(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		Text    string  `json:"text"`
		ChatIDs []int64 `json:"chat_ids"`
	}
	if err := readJSON(w, r, 32<<10, &input); err != nil {
		writeJSONInputError(w, err, "provide a message and at least one group")
		return
	}
	input.Text = strings.TrimSpace(input.Text)
	if input.Text == "" || len(utf16.Encode([]rune(input.Text))) > 4096 {
		writeError(w, http.StatusBadRequest, "message must contain 1–4096 characters")
		return
	}
	if len(input.ChatIDs) == 0 || len(input.ChatIDs) > maxBroadcastGroups {
		writeError(w, http.StatusBadRequest, "select between 1 and 500 groups")
		return
	}

	selected := make(map[int64]struct{}, len(input.ChatIDs))
	for _, id := range input.ChatIDs {
		if id >= 0 {
			writeError(w, http.StatusBadRequest, "invalid group selection")
			return
		}
		if _, duplicate := selected[id]; duplicate {
			writeError(w, http.StatusBadRequest, "a group was selected more than once")
			return
		}
		selected[id] = struct{}{}
	}

	groups, err := database.ListManagedGroups(board.OwnerID, board.ID)
	if err != nil {
		writeInternalError(w, "load groups for broadcast", err)
		return
	}
	targets := make([]database.ManagedGroup, 0, len(input.ChatIDs))
	for _, group := range groups {
		if _, include := selected[group.ChatID]; !include {
			continue
		}
		if !group.Enabled {
			writeError(w, http.StatusBadRequest, "disabled groups cannot receive broadcasts")
			return
		}
		targets = append(targets, group)
	}
	if len(targets) != len(input.ChatIDs) {
		writeError(w, http.StatusBadRequest, "one or more selected groups do not belong to this board")
		return
	}

	bot, err := s.botForBoard(board)
	if err != nil {
		writeInternalError(w, "decrypt board bot token", err)
		return
	}
	jobID, err := randomToken(18)
	if err != nil {
		writeInternalError(w, "create broadcast ID", err)
		return
	}
	now := time.Now().UTC()
	job := &database.ManagedBroadcast{
		ID:        jobID,
		BoardID:   board.ID,
		OwnerID:   board.OwnerID,
		Text:      input.Text,
		TargetIDs: input.ChatIDs,
		Status:    "running",
		Failures:  []database.ManagedBroadcastFailure{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	ctx, cancel := context.WithCancel(context.Background())
	key := board.ID + ":" + jobID

	s.broadcastMu.Lock()
	for activeKey := range s.activeJobs {
		if strings.HasPrefix(activeKey, board.ID+":") {
			s.broadcastMu.Unlock()
			cancel()
			writeError(w, http.StatusConflict, "a broadcast is already running for this board")
			return
		}
	}
	if err := database.CreateManagedBroadcast(job); err != nil {
		s.broadcastMu.Unlock()
		cancel()
		writeInternalError(w, "create broadcast", err)
		return
	}
	s.activeJobs[key] = cancel
	s.broadcastMu.Unlock()

	go s.runBroadcast(ctx, key, bot, job, targets)
	writeJSON(w, http.StatusAccepted, toBroadcastView(job))
}

func (s *Server) listBroadcasts(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	broadcasts, err := database.ListManagedBroadcasts(board.OwnerID, board.ID, 20)
	if err != nil {
		writeInternalError(w, "list broadcasts", err)
		return
	}
	views := make([]broadcastView, 0, len(broadcasts))
	for i := range broadcasts {
		views = append(views, toBroadcastView(&broadcasts[i]))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) getBroadcast(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	broadcastID := r.PathValue("broadcastID")
	if len(broadcastID) < 16 || len(broadcastID) > 64 || !isSafeID(broadcastID) {
		writeError(w, http.StatusNotFound, "broadcast not found")
		return
	}
	job, err := database.GetManagedBroadcast(board.OwnerID, board.ID, broadcastID)
	if err != nil {
		if errors.Is(err, database.ErrManagedBroadcastNotFound) {
			writeError(w, http.StatusNotFound, "broadcast not found")
			return
		}
		writeInternalError(w, "get broadcast", err)
		return
	}
	writeJSON(w, http.StatusOK, toBroadcastView(job))
}

func (s *Server) cancelBroadcast(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	broadcastID := r.PathValue("broadcastID")
	if len(broadcastID) < 16 || len(broadcastID) > 64 || !isSafeID(broadcastID) {
		writeError(w, http.StatusNotFound, "broadcast not found")
		return
	}
	job, err := database.GetManagedBroadcast(board.OwnerID, board.ID, broadcastID)
	if err != nil {
		if errors.Is(err, database.ErrManagedBroadcastNotFound) {
			writeError(w, http.StatusNotFound, "broadcast not found")
			return
		}
		writeInternalError(w, "get broadcast before cancel", err)
		return
	}
	if job.Status != "running" {
		writeError(w, http.StatusConflict, "broadcast is no longer running")
		return
	}

	s.broadcastMu.Lock()
	cancel := s.activeJobs[board.ID+":"+broadcastID]
	s.broadcastMu.Unlock()
	if cancel == nil {
		writeError(w, http.StatusConflict, "broadcast is no longer running")
		return
	}
	cancel()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "cancelling"})
}

func (s *Server) runBroadcast(
	ctx context.Context,
	key string,
	bot *telegramBot,
	job *database.ManagedBroadcast,
	targets []database.ManagedGroup,
) {
	defer func() {
		s.broadcastMu.Lock()
		delete(s.activeJobs, key)
		s.broadcastMu.Unlock()
	}()

	for _, target := range targets {
		if ctx.Err() != nil {
			job.Status = "cancelled"
			break
		}

		err := sendBroadcastMessage(ctx, bot, target.ChatID, job.Text)
		job.Completed++
		if err != nil {
			job.Failures = append(job.Failures, database.ManagedBroadcastFailure{
				ChatID:  target.ChatID,
				Message: limitText(safeTelegramError(err), 300),
			})
		} else {
			job.Succeeded++
		}
		job.UpdatedAt = time.Now().UTC()
		if err := database.UpdateManagedBroadcast(job); err != nil {
			utils.Log.Errorf("dashboard: save broadcast progress %s: %v", job.ID, err)
		}

		if job.Completed < len(targets) {
			timer := time.NewTimer(broadcastSendDelay)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				job.Status = "cancelled"
			case <-timer.C:
			}
			if job.Status == "cancelled" {
				break
			}
		}
	}

	if job.Status == "running" {
		if len(job.Failures) > 0 {
			job.Status = "completed_with_errors"
		} else {
			job.Status = "completed"
		}
	}
	job.EndedAt = time.Now().UTC()
	job.UpdatedAt = job.EndedAt
	if err := database.UpdateManagedBroadcast(job); err != nil {
		utils.Log.Errorf("dashboard: save final broadcast state %s: %v", job.ID, err)
	}
}

func sendBroadcastMessage(ctx context.Context, bot *telegramBot, chatID int64, text string) error {
	const maxAttempts = 3
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err := bot.sendMessage(ctx, chatID, text)
		if err == nil {
			return nil
		}
		var apiErr *telegramAPIError
		if !errors.As(err, &apiErr) || apiErr.Code != http.StatusTooManyRequests || apiErr.RetryAfter <= 0 || apiErr.RetryAfter > 60 || attempt+1 == maxAttempts {
			return err
		}
		timer := time.NewTimer(time.Duration(apiErr.RetryAfter) * time.Second)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
	return errors.New("broadcast retry limit reached")
}

func (s *Server) cancelBoardJobs(boardID string) {
	prefix := boardID + ":"
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	for key, cancel := range s.activeJobs {
		if strings.HasPrefix(key, prefix) {
			cancel()
		}
	}
}

func toBroadcastView(job *database.ManagedBroadcast) broadcastView {
	return broadcastView{
		ID:        job.ID,
		Text:      job.Text,
		Total:     len(job.TargetIDs),
		Completed: job.Completed,
		Succeeded: job.Succeeded,
		Failed:    append([]database.ManagedBroadcastFailure{}, job.Failures...),
		Status:    job.Status,
		CreatedAt: job.CreatedAt,
		UpdatedAt: job.UpdatedAt,
		EndedAt:   job.EndedAt,
	}
}

func safeTelegramError(err error) string {
	var apiErr *telegramAPIError
	if errors.As(err, &apiErr) {
		return fmt.Sprintf("Telegram error %d: %s", apiErr.Code, apiErr.Message)
	}
	return err.Error()
}

func limitText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
