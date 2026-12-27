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

package modules

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"

	td "github.com/AshokShau/gotdbot"

	"xeonmusic/config"
	"xeonmusic/internal/core"
	"xeonmusic/internal/database"
	"xeonmusic/internal/locales"
	"xeonmusic/internal/utils"
)

const (
	broadcastDelay        = 400 * time.Millisecond // pause between two sends
	broadcastProgressTick = 5 * time.Second        // how often the progress message is edited
)

// activeBroadcast is the running broadcast; only one may run at a time.
var activeBroadcast atomic.Pointer[broadcast]

func init() {
	helpTexts["broadcast"] = `<aside>Send an announcement to all served groups and DM users (runs asynchronously).</aside>
<h4>📌 Usage</h4>
<table bordered striped compact>
<tr><td><code>/broadcast [flags] &lt;text&gt;</code></td><td>Broadcast text</td></tr>
<tr><td><code>/broadcast [flags]</code> <i>(reply)</i></td><td>Broadcast replied message</td></tr>
<tr><td><code>/broadcast -cancel</code></td><td>Stop an active broadcast</td></tr>
</table>
<h4>🚩 Flags</h4>
<table bordered striped compact>
<tr><td><code>-nochat</code></td><td>Skip groups (users only)</td></tr>
<tr><td><code>-nouser</code></td><td>Skip users (groups only)</td></tr>
<tr><td><code>-copy</code></td><td>Send without forwarded tag</td></tr>
<tr><td><code>-pin</code></td><td>Pin silently in groups</td></tr>
</table>
<footer>Put flags before the message text. Example: <code>/broadcast -copy -pin</code></footer>`

	helpTexts["gcast"] = helpTexts["broadcast"]
	helpTexts["bcast"] = helpTexts["broadcast"]
}

type broadcastFlags struct {
	noChat, noUser, copy, pin, cancel bool
}

type broadcastTarget struct {
	id   int64
	user bool
}

// tally counts the outcome of the sends to one kind of target.
type tally struct{ total, sent, failed int }

func (t tally) line(chatID int64, key string) string {
	done := t.sent + t.failed
	progress := 0.0
	if t.total > 0 {
		progress = float64(done) / float64(t.total) * 100
	}
	return F(chatID, key, locales.Arg{
		"done":     done,
		"total":    t.total,
		"progress": fmt.Sprintf("%.1f", progress),
	})
}

// broadcast is one running broadcast. Only run touches the counters; the
// cancel button just cancels ctx.
type broadcast struct {
	c           *td.Client
	reply       *td.Message // message to forward or copy; nil when text is sent
	text        string
	parseMode   string
	sendRich    bool
	richButtons []core.BroadcastButton
	markup      td.ReplyMarkup
	copy        bool
	pin         bool
	targets     []broadcastTarget

	progress     *td.Message
	ctx          context.Context
	cancel       context.CancelFunc
	started      time.Time
	chats, users tally
	errs         strings.Builder // one line per failed target
}

func broadcastHandler(c *td.Client, m *td.Message) error {
	if !checkOwner(c, m) {
		return nil
	}
	chatID := m.ChatID()

	flags, text := parseBroadcast(m)
	if flags.cancel {
		return handleBroadcastCancel(c, m)
	}
	if activeBroadcast.Load() != nil {
		_, err := m.ReplyText(c, F(chatID, "broadcast_already_running"), nil)
		return err
	}

	var reply *td.Message
	if m.ReplyToMessageID() > 0 {
		var err error
		if reply, err = m.GetRepliedMessage(c); err != nil {
			utils.Log.Errorf("broadcast: cannot get the replied message: %v", err)
			_, rerr := m.ReplyText(c, "❌ Failed to get the replied message:\n<code>"+
				html.EscapeString(err.Error())+"</code>", nil)
			return rerr
		}
	}
	if reply == nil && text == "" {
		_, err := m.ReplyText(c, F(chatID, "broadcast_no_content", locales.Arg{"cmd": getCommand(m)}), nil)
		return err
	}

	// Chats first, then users.
	var targets []broadcastTarget
	job := &broadcast{c: c, reply: reply, text: text, copy: flags.copy, pin: flags.pin}
	if !flags.noChat {
		ids, err := database.ServedChats()
		if err != nil {
			return replyBroadcastError(c, m, "broadcast_fetch_chats_failed", err)
		}
		for _, id := range ids {
			targets = append(targets, broadcastTarget{id: id})
		}
		job.chats.total = len(ids)
	}
	if !flags.noUser {
		ids, err := database.ServedUsers()
		if err != nil {
			return replyBroadcastError(c, m, "broadcast_fetch_users_failed", err)
		}
		for _, id := range ids {
			targets = append(targets, broadcastTarget{id: id, user: true})
		}
		job.users.total = len(ids)
	}
	if len(targets) == 0 {
		_, err := m.ReplyText(c, F(chatID, "broadcast_no_targets"), nil)
		return err
	}

	job.targets = targets
	job.started = time.Now()
	job.ctx, job.cancel = context.WithCancel(context.Background())

	if !activeBroadcast.CompareAndSwap(nil, job) {
		job.cancel()
		_, err := m.ReplyText(c, F(chatID, "broadcast_already_running"), nil)
		return err
	}

	progress, err := m.ReplyText(c, F(chatID, "broadcast_initializing"),
		&td.SendMessageOpts{ReplyMarkup: core.GetBroadcastCancelKeyboard(chatID)})
	if err != nil {
		activeBroadcast.CompareAndSwap(job, nil)
		job.cancel()
		utils.Log.Errorf("broadcast: failed to send the progress message: %v", err)
		return nil
	}
	job.progress = progress

	go job.run()
	return nil
}

func StartDashboardBroadcast(text string, buttons []core.BroadcastButton) (int, error) {
	chatIDs, err := database.ServedChats()
	if err != nil {
		return 0, fmt.Errorf("load served groups: %w", err)
	}
	if len(chatIDs) == 0 {
		return 0, fmt.Errorf("there are no served groups to message")
	}
	if core.Bot == nil {
		return 0, fmt.Errorf("the primary bot is not running")
	}
	text = normalizeDashboardBroadcastLineBreaks(text)
	formatted, err := core.Bot.GetFormattedText(dashboardBroadcastValidationHTML(text), nil, td.ParseModeHTML)
	if err != nil {
		return 0, fmt.Errorf("invalid rich message formatting: %w", err)
	}
	if strings.TrimSpace(formatted.Text) == "" || len(utf16.Encode([]rune(formatted.Text))) > 4096 {
		return 0, fmt.Errorf("rich message must contain 1–4096 characters")
	}
	if _, err := dashboardRichBroadcastContent(text, buttons); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &broadcast{
		c:           core.Bot,
		text:        text,
		sendRich:    true,
		richButtons: buttons,
		targets:     make([]broadcastTarget, 0, len(chatIDs)),
		ctx:         ctx,
		cancel:      cancel,
		started:     time.Now(),
	}
	for _, chatID := range chatIDs {
		job.targets = append(job.targets, broadcastTarget{id: chatID})
	}
	job.chats.total = len(job.targets)
	if !activeBroadcast.CompareAndSwap(nil, job) {
		cancel()
		return 0, fmt.Errorf("a broadcast is already running")
	}
	go job.run()
	return len(job.targets), nil
}

func normalizeDashboardBroadcastLineBreaks(text string) string {
	replacer := strings.NewReplacer("\r\n", "<br/>", "\r", "<br/>", "\n", "<br/>")
	return replacer.Replace(text)
}

func dashboardBroadcastValidationHTML(text string) string {
	replacer := strings.NewReplacer(
		"<br/>", "\n", "<br>", "\n",
		"<mark>", "<b>", "</mark>", "</b>",
		"<sub>", "<b>", "</sub>", "</b>",
		"<sup>", "<b>", "</sup>", "</b>",
		"<h1>", "<b>", "</h1>", "</b>",
		"<h2>", "<b>", "</h2>", "</b>",
		"<h3>", "<b>", "</h3>", "</b>",
		"<h4>", "<b>", "</h4>", "</b>",
		"<h5>", "<b>", "</h5>", "</b>",
		"<h6>", "<b>", "</h6>", "</b>",
	)
	return replacer.Replace(text)
}

func dashboardRichBroadcastContent(text string, buttons []core.BroadcastButton) (string, error) {
	if len(buttons) > 8 {
		return "", fmt.Errorf("a broadcast can have at most 8 rich buttons")
	}
	rows := make([][]string, 8)
	for _, button := range buttons {
		if button.Row < 1 || button.Row > len(rows) {
			return "", fmt.Errorf("rich button row must be between 1 and %d", len(rows))
		}
		if strings.TrimSpace(button.Text) == "" || len(utf16.Encode([]rune(button.Text))) > 64 {
			return "", fmt.Errorf("rich button label must contain 1–64 characters")
		}
		if len(button.URL) > 2048 {
			return "", fmt.Errorf("rich button URL must be 2048 bytes or fewer")
		}
		parsed, err := url.ParseRequestURI(button.URL)
		if err != nil || !parsed.IsAbs() || parsed.Hostname() == "" || parsed.User != nil ||
			(parsed.Scheme != "https" && parsed.Scheme != "http") {
			return "", fmt.Errorf("rich button URL must be an absolute http(s) URL")
		}

		style := ""
		switch button.Style {
		case "link":
		case "primary", "success", "danger":
			style = ` style="` + button.Style + `"`
		default:
			return "", fmt.Errorf("rich button style %q is unsupported", button.Style)
		}
		rows[button.Row-1] = append(rows[button.Row-1], fmt.Sprintf(
			`<tg-button type="url"%s url="%s">%s</tg-button>`,
			style,
			html.EscapeString(button.URL),
			html.EscapeString(button.Text),
		))
	}

	var content strings.Builder
	content.WriteString(text)
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		content.WriteString("\n\n<tg-button-row>")
		content.WriteString(strings.Join(row, ""))
		content.WriteString("</tg-button-row>")
	}
	return content.String(), nil
}

// parseBroadcast reads the flags at the start of the command and returns them
// with the text that follows. A dash-word that is not a flag starts the text.
func parseBroadcast(m *td.Message) (broadcastFlags, string) {
	var f broadcastFlags
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.Text()), getCommand(m)))

	for strings.HasPrefix(rest, "-") {
		word, tail := rest, ""
		if i := strings.IndexAny(rest, " \t\r\n"); i >= 0 {
			word, tail = rest[:i], rest[i+1:]
		}

		switch strings.ToLower(strings.TrimLeft(word, "-")) {
		case "nochat", "user":
			f.noChat = true
		case "nouser", "chat":
			f.noUser = true
		case "copy":
			f.copy = true
		case "pin":
			f.pin = true
		case "cancel":
			f.cancel = true
		default:
			return f, rest
		}
		rest = strings.TrimSpace(tail)
	}
	return f, rest
}

func replyBroadcastError(c *td.Client, m *td.Message, key string, err error) error {
	_, rerr := m.ReplyText(c, F(m.ChatID(), key, locales.Arg{"error": html.EscapeString(err.Error())}), nil)
	if rerr != nil {
		return rerr
	}
	return err
}

func (b *broadcast) run() {
	defer activeBroadcast.CompareAndSwap(b, nil)
	defer func() {
		if r := recover(); r != nil {
			utils.Log.Errorf("broadcast: panic recovered: %v", r)
		}
		b.report(true)
		b.sendErrors()
		b.cancel()
	}()

	lastReport := time.Now()
	for _, t := range b.targets {
		if b.ctx.Err() != nil {
			return
		}

		counts := &b.chats
		if t.user {
			counts = &b.users
		}
		if err := b.send(t); err != nil {
			counts.failed++
			fmt.Fprintf(&b.errs, "[%d] - [%v]\n", t.id, err)
			utils.Log.Errorf("broadcast: %d: %v", t.id, err)
		} else {
			counts.sent++
		}

		if time.Since(lastReport) >= broadcastProgressTick {
			b.report(false)
			lastReport = time.Now()
		}
		if !b.sleep(broadcastDelay) {
			return
		}
	}
}

// send delivers the broadcast to one target.
func (b *broadcast) send(t broadcastTarget) error {
	richText := b.text
	if b.sendRich {
		var err error
		richText, err = b.renderDashboardBroadcastForTarget(t.id)
		if err != nil {
			return fmt.Errorf("render rich message: %w", err)
		}
	}
	var sent *td.Message
	err := b.withFloodWait(func() (err error) {
		sent, err = b.deliver(t.id, richText)
		return err
	})
	if err != nil {
		return fmt.Errorf("%s failed: %w", b.action(), err)
	}

	if b.pin {
		err := b.withFloodWait(func() error {
			return b.c.PinChatMessage(t.id, sent.Id, &td.PinChatMessageOpts{DisableNotification: true})
		})
		if err != nil {
			utils.Log.Errorf("broadcast: PinChatMessage failed for %d: %v", t.id, err)
		}
	}
	return nil
}

// withFloodWait runs fn and, whenever it hits a flood wait, sleeps it out
// however long it is and runs fn again. It stops on any other error, or when
// the broadcast is cancelled.
func (b *broadcast) withFloodWait(fn func() error) error {
	for {
		err := fn()
		if err == nil {
			return nil
		}
		wait := getFloodWait(err)
		if wait <= 0 || !b.sleep(time.Duration(wait)*time.Second) {
			return err
		}
	}
}

// action names the call that delivers the broadcast, for error messages.
func (b *broadcast) action() string {
	switch {
	case b.reply == nil:
		if b.sendRich {
			return "SendRichMessage"
		}
		return "SendMessage"
	case b.copy:
		return "Copy"
	default:
		return "Forward"
	}
}

func (b *broadcast) deliver(id int64, richText string) (*td.Message, error) {
	switch {
	case b.reply == nil:
		if b.sendRich {
			return b.c.SendRichMessageHTML(id, richText, nil)
		}
		opts := &td.SendMessageOpts{ReplyMarkup: b.markup}
		if b.parseMode != "" {
			opts.ParseMode = b.parseMode
		}
		return b.c.SendMessage(id, b.text, opts)
	case b.copy:
		return b.reply.Copy(b.c, id, &td.CopyMessageOpts{})
	default:
		return b.reply.Forward(b.c, id, &td.ForwardMessageOpts{})
	}
}

func (b *broadcast) renderDashboardBroadcastForTarget(chatID int64) (string, error) {
	groupVariable := strings.Contains(b.text, "{group}") || strings.Contains(b.text, "{groupname}")
	if !groupVariable && !strings.Contains(b.text, "{time}") {
		return dashboardRichBroadcastContent(b.text, b.richButtons)
	}

	groupName := ""
	if groupVariable {
		chat, err := b.c.GetChat(chatID)
		if err != nil {
			return "", fmt.Errorf("load target group details: %w", err)
		}
		if chat == nil || strings.TrimSpace(chat.Title) == "" {
			return "", fmt.Errorf("target group has no title")
		}
		groupName = chat.Title
	}

	now := time.Now()
	body := dashboardBroadcastVariables(b.text, groupName, now)
	formatted, err := b.c.GetFormattedText(dashboardBroadcastValidationHTML(body), nil, td.ParseModeHTML)
	if err != nil {
		return "", fmt.Errorf("validate rendered rich message: %w", err)
	}
	if strings.TrimSpace(formatted.Text) == "" || len(utf16.Encode([]rune(formatted.Text))) > 4096 {
		return "", fmt.Errorf("rendered rich message must contain 1–4096 characters")
	}
	return dashboardRichBroadcastContent(body, b.richButtons)
}

func dashboardBroadcastVariables(text, groupName string, now time.Time) string {
	text = strings.ReplaceAll(text, "{groupname}", html.EscapeString(groupName))
	text = strings.ReplaceAll(text, "{group}", html.EscapeString(groupName))
	return strings.ReplaceAll(text, "{time}", now.Format("03:04 PM"))
}

// sleep waits for d and reports false if the broadcast was cancelled meanwhile.
func (b *broadcast) sleep(d time.Duration) bool {
	select {
	case <-b.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// report edits the progress message; the final report drops the cancel button.
func (b *broadcast) report(final bool) {
	if b.progress == nil {
		return
	}
	chatID := b.progress.ChatID()
	var sb strings.Builder

	switch {
	case !final:
		sb.WriteString(F(chatID, "broadcast_progress_header") + "\n\n")
	case b.ctx.Err() != nil:
		sb.WriteString(F(chatID, "broadcast_cancel_done") + "\n\n")
	}

	if b.chats.total > 0 {
		sb.WriteString(b.chats.line(chatID, "broadcast_total_chats") + "\n")
	}
	if b.users.total > 0 {
		sb.WriteString(b.users.line(chatID, "broadcast_total_users") + "\n")
	}
	sb.WriteString("\n")

	if b.chats.failed > 0 {
		sb.WriteString(F(chatID, "broadcast_failed_chats", locales.Arg{"count": b.chats.failed}) + "\n")
	}
	if b.users.failed > 0 {
		sb.WriteString(F(chatID, "broadcast_failed_users", locales.Arg{"count": b.users.failed}) + "\n")
	}
	sb.WriteString(F(chatID, "broadcast_elapsed", locales.Arg{
		"elapsed": utils.FormatDuration(int(time.Since(b.started).Seconds())),
	}))

	if final {
		sent, total := b.chats.sent+b.users.sent, b.chats.total+b.users.total
		rate := 0.0
		if total > 0 {
			rate = float64(sent) / float64(total) * 100
		}
		sb.WriteString("\n\n" + F(chatID, "broadcast_success_rate", locales.Arg{
			"rate":  fmt.Sprintf("%.1f", rate),
			"sent":  sent,
			"total": total,
		}))
	}

	var opts *td.EditMessageTextOpts
	if !final {
		opts = &td.EditMessageTextOpts{ReplyMarkup: core.GetBroadcastCancelKeyboard(chatID)}
	}
	_, _ = b.progress.EditText(b.c, sb.String(), opts)
}

// sendErrors replies to the progress message with the failures as a file.
func (b *broadcast) sendErrors() {
	if b.progress == nil || b.errs.Len() == 0 {
		return
	}

	file := filepath.Join(os.TempDir(), "broadcast_errors.txt")
	if err := os.WriteFile(file, []byte(b.errs.String()), 0o600); err != nil {
		utils.Log.Errorf("broadcast: failed to write the error file: %v", err)
		return
	}
	defer os.Remove(file)

	_, _ = b.progress.ReplyDocument(b.c, &td.InputFileLocal{Path: file}, nil)
}

// stopBroadcast cancels the running broadcast, reporting whether there was one.
func stopBroadcast() bool {
	b := activeBroadcast.Load()
	if b == nil {
		return false
	}
	b.cancel()
	return true
}

func handleBroadcastCancel(c *td.Client, m *td.Message) error {
	key := "broadcast_not_running"
	if stopBroadcast() {
		key = "broadcast_cancel_success"
	}
	_, err := m.ReplyText(c, F(m.ChatID(), key), nil)
	return err
}

func broadcastCancelCB(c *td.Client, cb *td.UpdateNewCallbackQuery) error {
	key := "broadcast_cancel_done"
	switch {
	case cb.SenderUserId != config.OwnerID:
		key = "broadcast_cancel_owner_only"
	case !stopBroadcast():
		key = "broadcast_cancel_none_running"
	}
	cb.Answer(c, F(cb.ChatId, key), &td.CallbackAnswerOpts{ShowAlert: true})
	return nil
}
