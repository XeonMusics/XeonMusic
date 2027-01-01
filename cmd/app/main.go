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

package main

/*
#cgo CFLAGS: -I../../
#cgo linux LDFLAGS: -L ../../ -lntgcalls -lm -lz
#cgo darwin LDFLAGS: -L ../../ -lntgcalls -lc++ -lz -lbz2 -liconv -framework AVFoundation -framework AudioToolbox -framework CoreAudio -framework QuartzCore -framework CoreMedia -framework VideoToolbox -framework AppKit -framework Metal -framework MetalKit -framework OpenGL -framework IOSurface -framework ScreenCaptureKit

// Windows is supported only through the dynamically linked library.
#cgo windows LDFLAGS: -L../../ -lntgcalls
#include "ntgcalls/ntgcalls.h"
#include "glibc_compatibility.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	"sort"
	"sync"
	"time"

	td "github.com/AshokShau/gotdbot"

	"xeonmusic/config"
	cookiefiles "xeonmusic/config/cookies"
	"xeonmusic/internal/core"
	"xeonmusic/internal/dashboard"
	"xeonmusic/internal/database"
	"xeonmusic/internal/locales"
	"xeonmusic/internal/modules"
	"xeonmusic/internal/platforms"
	"xeonmusic/internal/utils"
)

var dashboardChatTitles sync.Map
var errRestartRequested = errors.New("dashboard requested process restart")

type replaceableHandler struct {
	mu      sync.RWMutex
	handler http.Handler
}

func newReplaceableHandler(handler http.Handler) *replaceableHandler {
	return &replaceableHandler{handler: handler}
}

func (h *replaceableHandler) Set(handler http.Handler) {
	h.mu.Lock()
	h.handler = handler
	h.mu.Unlock()
}

func (h *replaceableHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	handler := h.handler
	h.mu.RUnlock()
	handler.ServeHTTP(w, r)
}

func main() {
	if err := run(); err != nil {
		if errors.Is(err, errRestartRequested) {
			if restartErr := restartProcess(); restartErr != nil {
				fmt.Fprintf(os.Stderr, "restart failed: %v\n", restartErr)
				os.Exit(1)
			}
			return
		}
		utils.Log.Errorf("fatal: %v", err)
		os.Exit(1)
	}
}

func run() error {
	defer utils.CloseLog()

	if err := config.Load(); err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if err := checkDependencies(); err != nil {
		return fmt.Errorf("dependency check failed: %w", err)
	}

	if err := refreshDirs(); err != nil {
		return fmt.Errorf("failed to refresh directories: %w", err)
	}

	dashboardRoute := newReplaceableHandler(dashboard.StartingHandler())
	server := startHTTPServer(dashboardRoute)

	utils.Log.Debug("Initializing MongoDB...")

	closeDB, err := database.Init(config.MongoURI)
	if err != nil {
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	defer closeDB()
	if err := database.RecoverInterruptedAudioDeliveries(); err != nil {
		return fmt.Errorf("failed to recover audio deliveries: %w", err)
	}

	utils.Log.Info("Database connected successfully")

	overrides, err := dashboard.LoadRuntimeConfigOverrides(config.DashboardMasterKey)
	if err != nil {
		return fmt.Errorf("failed to load dashboard config overrides: %w", err)
	}
	if err := config.ApplyRuntimeOverrides(overrides); err != nil {
		return fmt.Errorf("failed to apply dashboard config overrides: %w", err)
	}
	cookiefiles.Initialize()
	if err := dashboard.RestorePrimaryCookies(config.DashboardMasterKey); err != nil {
		utils.Log.Warnf("Failed to restore dashboard cookies: %v", err)
	}

	if err := locales.Load(); err != nil {
		return fmt.Errorf("failed to load locales: %w", err)
	}

	utils.Log.Debug("Initializing clients...")

	shutdownCore, err := core.Init()
	if err != nil {
		return fmt.Errorf("failed to initialize core: %w", err)
	}
	defer shutdownCore()

	core.F = modules.F

	platforms.OnCookieAuthenticationFailure = func() {
		if config.OwnerID <= 0 || core.Bot == nil {
			utils.Log.Warn("YouTube cookies were rejected; owner notification is unavailable")
			return
		}
		go func() {
			_, err := core.Bot.SendMessage(
				config.OwnerID,
				"Your YouTube download cookies were rejected. Refresh the configured cookie file in the dashboard or hosting configuration. Cookie contents are not included in this alert.",
				nil,
			)
			if err != nil {
				utils.Log.Warnf("Failed to notify the owner about rejected YouTube cookies: %v", err)
			}
		}()
	}

	if err := database.InitAssistantIndexes(core.Assistants.Count()); err != nil {
		return fmt.Errorf("failed to init assistants: %w", err)
	}

	botInfo := core.Bot.Me()
	var primaryBotID int64
	var primaryBotUsername string
	if botInfo != nil {
		primaryBotID = botInfo.Id
		if botInfo.Usernames != nil && len(botInfo.Usernames.ActiveUsernames) > 0 {
			primaryBotUsername = botInfo.Usernames.ActiveUsernames[0]
		}
	}
	restartRequests := make(chan struct{}, 1)
	dashboardServer, dashboardErr := dashboard.NewServer(
		config.OwnerID,
		primaryBotID,
		primaryBotUsername,
		config.DashboardMasterKey,
		config.DashboardUsername,
		config.DashboardPassword,
		dashboard.DashboardServices{
			ActiveRooms:          dashboardActiveRooms,
			ChatTitle:            dashboardChatTitle,
			ChatPermissions:      dashboardChatPermissions,
			Playback:             modules.DashboardControl,
			ValidateAudioChannel: validateDashboardAudioChannel,
			DeliverAudio:         deliverDashboardAudio,
			Broadcast: func(text string, buttons []dashboard.BroadcastButton) (int, error) {
				richButtons := make([]core.BroadcastButton, len(buttons))
				for i, button := range buttons {
					richButtons[i] = core.BroadcastButton{
						Text:  button.Text,
						URL:   button.URL,
						Style: button.Style,
						Row:   button.Row,
					}
				}
				return modules.StartDashboardBroadcast(text, richButtons)
			},
			ReadRuntimeConfig:   database.RuntimeConfigOverrides,
			SaveRuntimeConfig:   database.SaveRuntimeConfigOverride,
			DeleteRuntimeConfig: database.DeleteRuntimeConfigOverride,
			SavePrimaryCookie:   database.SavePrimaryCookie,
			ClearPrimaryCookie:  database.ClearPrimaryCookie,
			SaveCookieLinks:     database.SavePrimaryCookieLinks,
			ClearCookieLinks:    database.ClearPrimaryCookieLinks,
			RequestRestart: func() error {
				select {
				case restartRequests <- struct{}{}:
					return nil
				default:
					return errors.New("a restart is already pending")
				}
			},
		},
	)
	if dashboardErr != nil {
		dashboardRoute.Set(dashboard.SetupRequiredHandler(dashboardErr))
	} else {
		dashboardRoute.Set(dashboardServer.Handler())
	}

	modules.Init(core.Bot, core.Assistants)

	enableInlineMode(core.Bot)

	botIdle := make(chan struct{})
	go func() {
		core.Bot.Idle()
		close(botIdle)
	}()

	select {
	case <-restartRequests:
		utils.Log.Info("Restart requested from dashboard")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			return fmt.Errorf("failed to shut down dashboard before restart: %w", err)
		}
		return errRestartRequested
	case <-botIdle:
		return nil
	}
}

func dashboardActiveRooms() ([]dashboard.ActiveRoomView, error) {
	rooms := core.Rooms.All()
	active := make([]dashboard.ActiveRoomView, 0, len(rooms))
	for _, room := range rooms {
		if room == nil {
			continue
		}
		snapshot := room.Snapshot()
		if !snapshot.Active() {
			continue
		}
		chatID := room.ControlChat()
		if chatID == 0 {
			chatID = room.ChatID
		}
		playback := "idle"
		switch snapshot.Playback {
		case core.PlaybackPlaying:
			playback = "playing"
		case core.PlaybackPaused:
			playback = "paused"
		case core.PlaybackMuted:
			playback = "muted"
		}
		var current *dashboard.TrackView
		if snapshot.Track != nil {
			current = &dashboard.TrackView{
				Title:     snapshot.Track.Title,
				Duration:  snapshot.Track.Duration,
				Requester: snapshot.Track.Requester,
			}
		}
		queue := room.Queue()
		tracks := make([]dashboard.TrackView, 0, len(queue))
		for _, track := range queue {
			if track != nil {
				tracks = append(tracks, dashboard.TrackView{
					Title:     track.Title,
					Duration:  track.Duration,
					Requester: track.Requester,
				})
			}
		}
		active = append(active, dashboard.ActiveRoomView{
			ChatID:    chatID,
			ChatTitle: dashboardChatTitle(chatID),
			Playback:  playback,
			Position:  snapshot.Position,
			Current:   current,
			Queue:     tracks,
		})
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].ChatID < active[j].ChatID
	})
	return active, nil
}

func validateDashboardAudioChannel(channelID int64) error {
	if core.Bot == nil || channelID >= 0 {
		return errors.New("invalid or unavailable Telegram bot")
	}
	chat, err := core.Bot.GetChat(channelID)
	if err != nil || chat == nil {
		return errors.New("Telegram channel is unavailable")
	}
	channel, ok := chat.Type.(*td.ChatTypeSupergroup)
	if !ok || !channel.IsChannel {
		return errors.New("destination is not a Telegram channel")
	}
	me := core.Bot.Me()
	if me == nil || me.Id == 0 {
		me, err = core.Bot.GetMe()
		if err != nil || me == nil {
			return errors.New("Telegram bot identity is unavailable")
		}
	}
	member, err := core.Bot.GetChatMember(channelID, &td.MessageSenderUser{UserId: me.Id})
	if err != nil || member == nil {
		return errors.New("Telegram bot membership is unavailable")
	}
	switch status := member.Status.(type) {
	case *td.ChatMemberStatusCreator:
		return nil
	case *td.ChatMemberStatusAdministrator:
		if status.Rights != nil && status.Rights.CanPostMessages {
			return nil
		}
	}
	return errors.New("Telegram bot does not have permission to post in the channel")
}

func deliverDashboardAudio(channelID int64, path, title, performer string) (int64, error) {
	if core.Bot == nil {
		return 0, errors.New("Telegram bot is unavailable")
	}
	message, err := core.Bot.SendMessageContent(channelID, &td.InputMessageAudio{
		Audio: &td.InputAudio{
			Audio:     &td.InputFileLocal{Path: path},
			Title:     title,
			Performer: performer,
		},
	}, nil)
	if err != nil {
		return 0, err
	}
	if message == nil || message.Id <= 0 {
		return 0, errors.New("Telegram returned no message ID")
	}
	return message.Id, nil
}

func dashboardChatPermissions(chatID int64) (bool, bool, error) {
	if core.Bot == nil {
		return false, false, errors.New("primary bot is not running")
	}
	me := core.Bot.Me()
	if me == nil || me.Id == 0 {
		var err error
		me, err = core.Bot.GetMe()
		if err != nil {
			return false, false, fmt.Errorf("load bot identity: %w", err)
		}
	}
	if me == nil || me.Id == 0 {
		return false, false, errors.New("primary bot identity is unavailable")
	}

	chat, err := core.Bot.GetChat(chatID)
	if err != nil {
		return false, false, fmt.Errorf("load group: %w", err)
	}
	if chat == nil {
		return false, false, errors.New("group is unavailable")
	}
	isChannel := false
	switch chatType := chat.Type.(type) {
	case *td.ChatTypeBasicGroup:
	case *td.ChatTypeSupergroup:
		isChannel = chatType.IsChannel
	default:
		return false, false, errors.New("chat is not a group")
	}

	member, err := core.Bot.GetChatMember(chatID, &td.MessageSenderUser{UserId: me.Id})
	if err != nil {
		return false, false, fmt.Errorf("load bot membership: %w", err)
	}
	if member == nil {
		return false, false, errors.New("bot membership is unavailable")
	}
	switch status := member.Status.(type) {
	case *td.ChatMemberStatusCreator:
		return true, true, nil
	case *td.ChatMemberStatusAdministrator:
		if isChannel {
			if status.Rights == nil {
				return false, false, errors.New("bot channel permissions are unavailable")
			}
			return true, status.Rights.CanPostMessages, nil
		}
		return true, true, nil
	case *td.ChatMemberStatusMember:
		if chat.Permissions == nil {
			return false, false, errors.New("group message permissions are unavailable")
		}
		return false, chat.Permissions.CanSendBasicMessages, nil
	case *td.ChatMemberStatusRestricted:
		if !status.IsMember {
			return false, false, nil
		}
		if status.Permissions == nil {
			return false, false, errors.New("bot message permissions are unavailable")
		}
		return false, status.Permissions.CanSendBasicMessages, nil
	case *td.ChatMemberStatusBanned, *td.ChatMemberStatusLeft:
		return false, false, nil
	default:
		return false, false, fmt.Errorf("unsupported bot membership status %T", member.Status)
	}
}

func dashboardChatTitle(chatID int64) string {
	if cached, ok := dashboardChatTitles.Load(chatID); ok {
		return cached.(string)
	}
	if core.Bot != nil {
		if chat, err := core.Bot.GetChat(chatID); err == nil && chat != nil && chat.Title != "" {
			dashboardChatTitles.Store(chatID, chat.Title)
			return chat.Title
		}
	}
	return fmt.Sprintf("Chat %d", chatID)
}

func enableInlineMode(c *td.Client) {
	if c == nil {
		return
	}
	supportsInline := true
	placeholder := "Search songs on YouTube..."
	if err := c.SetMySettings(&td.SetMySettingsOpts{
		SupportsInlineQueries:  &supportsInline,
		InlineQueryPlaceholder: &placeholder,
	}); err != nil {
		utils.Log.Debugf("Failed to enable inline mode: %v", err)
	}
}

func startHTTPServer(dashboardHandler http.Handler) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/debug/pprof", http.DefaultServeMux)
	mux.Handle("/debug/pprof/", http.DefaultServeMux)
	mux.Handle("/", dashboardHandler)
	server := &http.Server{
		Addr:              "0.0.0.0:" + config.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		utils.Log.Infof("HTTP server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil {
			if !errors.Is(err, http.ErrServerClosed) {
				utils.Log.Errorf("HTTP server failed: %v", err)
			}
		}
	}()
	return server
}

func refreshDirs() error {
	dirs := []string{
		"./cache",
		"./downloads",
	}

	for _, dir := range dirs {

		if err := os.RemoveAll(dir); err != nil {
			return err
		}

		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	return nil
}
