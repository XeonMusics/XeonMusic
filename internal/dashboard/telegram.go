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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const telegramAPIBase = "https://api.telegram.org"

type telegramBot struct {
	token  string
	client *http.Client
}

func newBotHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

type telegramResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

type telegramAPIError struct {
	Method     string
	Code       int
	Message    string
	RetryAfter int
}

func (e *telegramAPIError) Error() string {
	return fmt.Sprintf("Telegram %s failed (%d): %s", e.Method, e.Code, e.Message)
}

type telegramBotInfo struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type telegramChat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Username string `json:"username"`
}

type telegramChatMember struct {
	Status          string `json:"status"`
	CanSendMessages bool   `json:"can_send_messages"`
}

func newTelegramBot(token string, client *http.Client) *telegramBot {
	if client == nil {
		client = newBotHTTPClient()
	}
	return &telegramBot{
		token:  token,
		client: client,
	}
}

func (b *telegramBot) call(ctx context.Context, method string, args any, result any) error {
	body, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("encode Telegram %s request: %w", method, err)
	}
	endpoint := telegramAPIBase + "/bot" + url.PathEscape(b.token) + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create Telegram %s request: %s", method, b.redact(err.Error()))
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("request Telegram %s: %s", method, b.redact(err.Error()))
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("read Telegram %s response: %w", method, err)
	}
	var response telegramResponse
	if err := json.Unmarshal(payload, &response); err != nil {
		return fmt.Errorf("decode Telegram %s response: %w", method, err)
	}
	if !response.OK {
		return &telegramAPIError{
			Method:     method,
			Code:       response.ErrorCode,
			Message:    response.Description,
			RetryAfter: response.Parameters.RetryAfter,
		}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Telegram %s returned unexpected HTTP status %d", method, resp.StatusCode)
	}
	if result != nil {
		if err := json.Unmarshal(response.Result, result); err != nil {
			return fmt.Errorf("decode Telegram %s result: %w", method, err)
		}
	}
	return nil
}

func (b *telegramBot) redact(message string) string {
	message = strings.ReplaceAll(message, url.PathEscape(b.token), "[redacted]")
	return strings.ReplaceAll(message, b.token, "[redacted]")
}

func (b *telegramBot) getMe(ctx context.Context) (telegramBotInfo, error) {
	var info telegramBotInfo
	err := b.call(ctx, "getMe", struct{}{}, &info)
	return info, err
}

func (b *telegramBot) getChat(ctx context.Context, chatRef string) (telegramChat, error) {
	var chatID any
	if strings.HasPrefix(chatRef, "@") {
		chatID = chatRef
	} else {
		id, err := strconv.ParseInt(chatRef, 10, 64)
		if err != nil {
			return telegramChat{}, errors.New("group must be a numeric chat ID or @username")
		}
		chatID = id
	}

	var chat telegramChat
	err := b.call(ctx, "getChat", map[string]any{"chat_id": chatID}, &chat)
	return chat, err
}

func (b *telegramBot) getChatMember(ctx context.Context, chatID, userID int64) (telegramChatMember, error) {
	var member telegramChatMember
	err := b.call(ctx, "getChatMember", map[string]int64{
		"chat_id": chatID,
		"user_id": userID,
	}, &member)
	return member, err
}

func (b *telegramBot) sendMessage(ctx context.Context, chatID int64, text string) error {
	return b.call(ctx, "sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    text,
	}, nil)
}

func validateCanSend(member telegramChatMember) error {
	switch member.Status {
	case "creator", "administrator", "member":
		return nil
	case "restricted":
		if member.CanSendMessages {
			return nil
		}
	}
	return errors.New("the bot must be a group member with permission to send messages")
}
