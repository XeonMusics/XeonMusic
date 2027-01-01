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

package platforms

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	td "github.com/AshokShau/gotdbot"

	"xeonmusic/config/cookies"
	state "xeonmusic/internal/core/models"
	"xeonmusic/internal/utils"
)

const PlatformYtDlp state.PlatformName = "YtDlp"

type YtdlpPlatform struct{}

type ytdlpInfo struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Duration    float64     `json:"duration"`
	Thumbnail   string      `json:"thumbnail"`
	URL         string      `json:"webpage_url"`
	DirectURL   string      `json:"url"`
	OriginalURL string      `json:"original_url"`
	Uploader    string      `json:"uploader"`
	IsLive      bool        `json:"is_live"`
	Extractor   string      `json:"extractor"`
	Entries     []ytdlpInfo `json:"entries"`
}

var (
	bannedExtractors = map[string]bool{
		"alphaporno": true, "beeg": true, "behindkink": true, "bongacams": true,
		"cam4": true, "cammodels": true, "camsoda": true, "chaturbate": true,
		"drtuber": true, "eporner": true, "erocast": true, "eroprofile": true,
		"fourtube": true, "goshgay": true, "hellporno": true, "iwara": true,
		"lovehomeporn": true, "manyvids": true, "motherless": true, "murrtube": true,
		"nonktube": true, "noodlemagazine": true, "nubilesporn": true, "nuvid": true,
		"oftv": true, "peekvids": true, "pornbox": true, "pornflip": true,
		"pornhub": true, "pornotube": true, "pornovoisines": true, "pornoxo": true,
		"redgifs": true, "redtube": true, "rule34video": true, "sauceplus": true,
		"sexu": true, "slutload": true, "spankbang": true, "stripchat": true,
		"sunporno": true, "thisvid": true, "tnaflix": true, "toypics": true,
		"txxx": true, "xhamster": true, "xnxx": true, "xvideos": true,
		"xxxymovies": true, "youjizz": true, "youporn": true, "zenporn": true,
	}
	// audioOnlyExtractors are sites without video streams; a video request is
	// silently downgraded to audio.
	audioOnlyExtractors = map[string]bool{
		"soundcloud": true,
	}
	ytURLPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(youtube\.com|youtu\.be|music\.youtube\.com)`),
	}
	cookieAuthStatusMu sync.Mutex
	cookieAuthRejected bool
)

func init() {
	Register(&YtdlpPlatform{})
}

func (y *YtdlpPlatform) Name() state.PlatformName { return PlatformYtDlp }
func (y *YtdlpPlatform) Priority() int            { return 60 }

func (y *YtdlpPlatform) CanGet(query string) bool {
	if _, err := sanitizeMediaURL(query); err != nil {
		return false
	}
	parsed, err := url.Parse(query)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Host)
	return host != "t.me" &&
		host != "telegram.me" &&
		host != "telegram.dog" &&
		!strings.HasSuffix(host, ".t.me")
}

func (y *YtdlpPlatform) Get(query string, video bool) ([]*state.Track, error) {
	safeURL, err := sanitizeMediaURL(query)
	if err != nil {
		return nil, errUnsafeURL
	}

	info, err := y.extractMetadata(safeURL)
	if err != nil {
		return nil, fmt.Errorf("failed to extract metadata: %w", err)
	}

	if info.IsLive {
		return nil, errors.New("live streams are not supported")
	}

	if bannedExtractors[strings.ToLower(info.Extractor)] {
		return nil, errors.New("adult content is not allowed")
	}

	var tracks []*state.Track
	if len(info.Entries) > 0 {
		for _, entry := range info.Entries {
			if entry.IsLive || bannedExtractors[strings.ToLower(entry.Extractor)] {
				continue
			}
			tracks = append(tracks, y.toTrack(&entry, video))
		}
	} else {
		tracks = []*state.Track{y.toTrack(info, video)}
	}

	return tracks, nil
}

func (y *YtdlpPlatform) CanDownload(source state.PlatformName) bool {
	return source == PlatformYtDlp || source == PlatformYouTube
}

func (y *YtdlpPlatform) Download(
	ctx context.Context,
	track *state.Track,
	_ *td.Message,
) (string, error) {
	if f := y.findDownloaded(track); f != "" {
		utils.Log.Debug("YtDlp: cache hit " + f)
		return f, nil
	}

	safeURL, err := sanitizeMediaURL(track.URL)
	if err != nil {
		return "", errUnsafeURL
	}

	args := []string{
		"--no-playlist",
		"--geo-bypass",
		"--no-warnings",
		"--ignore-errors",
		"--no-check-certificate",
		"-q",
		"-o", trackPath(track, ".%(ext)s"),
	}

	if track.Video {
		args = append(args,
			"-f", "(bv*[height>=360][height<=720]/bv*[height<=1080]/bv*)+(ba[acodec=opus]/ba)/b",
		)
	} else {
		args = append(args,
			"-f", "ba[acodec=opus]/ba/b",
			"--concurrent-fragments", "4",
		)
	}

	var cookieFiles []string
	if y.isYouTubeURL(track.URL) {
		cookieFiles, err = cookies.GetCookieFiles()
		if err != nil {
			return "", fmt.Errorf("load YouTube cookie files: %w", err)
		}
	}

	argsWithoutCookies := append(append([]string(nil), args...), "--", safeURL)
	argsWithCookies := make([][]string, 0, len(cookieFiles))
	for _, cookieFile := range cookieFiles {
		withCookie := append(append([]string(nil), args...), "--cookies", cookieFile)
		withCookie = append(withCookie, "--", safeURL)
		argsWithCookies = append(argsWithCookies, withCookie)
	}

	runDownload := func(args []string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, "yt-dlp", args...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	cleanupPartialFiles := func() {
		files, _ := filepath.Glob(trackPath(track, ".*"))
		for _, f := range files {
			_ = os.Remove(f)
		}
	}
	stdout, stderr, err := runYtDlpWithCookieFallback(
		ctx,
		runDownload,
		cleanupPartialFiles,
		argsWithCookies,
		argsWithoutCookies,
	)

	if err != nil {
		cleanupPartialFiles()
		if isDownloadCancelled(err) || ctx.Err() != nil {
			return "", context.Canceled
		}
		return "", fmt.Errorf(
			"yt-dlp failed: %w\nstdout: %s\nstderr: %s",
			err, strings.TrimSpace(stdout), strings.TrimSpace(stderr),
		)
	}

	p := y.findDownloaded(track)
	if p == "" {
		return "", errors.New("yt-dlp produced no output file")
	}

	utils.Log.Infof("YtDlp: downloaded %s", p)
	return p, nil
}

func runYtDlpWithCookieFallback(
	ctx context.Context,
	run func([]string) (string, string, error),
	cleanup func(),
	argsWithCookies [][]string,
	argsWithoutCookies []string,
) (string, string, error) {
	if len(argsWithCookies) == 0 {
		return run(argsWithoutCookies)
	}

	for index, args := range argsWithCookies {
		stdout, stderr, err := run(args)
		if err == nil {
			markCookieAuthenticationSuccess()
			return stdout, stderr, nil
		}
		if isDownloadCancelled(err) || (ctx != nil && ctx.Err() != nil) {
			return stdout, stderr, err
		}
		if isYtDlpAuthenticationError(stderr) {
			if index+1 < len(argsWithCookies) {
				utils.Log.Warnf("YtDlp: cookie file %d was rejected; trying another configured cookie", index+1)
				cleanup()
				continue
			}
			reportCookieAuthenticationFailure()
			return stdout, stderr, err
		}

		utils.Log.Warn("YtDlp: download with cookies failed; retrying without cookies")
		cleanup()
		return run(argsWithoutCookies)
	}

	return run(argsWithoutCookies)
}

func reportCookieAuthenticationFailure() {
	if OnCookieAuthenticationFailure == nil {
		return
	}

	cookieAuthStatusMu.Lock()
	if cookieAuthRejected {
		cookieAuthStatusMu.Unlock()
		return
	}
	cookieAuthRejected = true
	handler := OnCookieAuthenticationFailure
	cookieAuthStatusMu.Unlock()

	handler()
}

func markCookieAuthenticationSuccess() {
	cookieAuthStatusMu.Lock()
	cookieAuthRejected = false
	cookieAuthStatusMu.Unlock()
}

func isYtDlpAuthenticationError(stderr string) bool {
	stderr = strings.ToLower(stderr)
	return strings.Contains(stderr, "sign in to confirm") ||
		strings.Contains(stderr, "login required") ||
		strings.Contains(stderr, "authentication required")
}

func (y *YtdlpPlatform) findDownloaded(track *state.Track) string {
	files, _ := filepath.Glob(trackPath(track, ".*"))
	for _, f := range files {
		if !strings.HasSuffix(f, ".part") && fileExists(f) {
			return f
		}
	}
	return ""
}

func (y *YtdlpPlatform) extractMetadata(urlStr string) (*ytdlpInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	args := []string{
		"-j", "--flat-playlist",
		"--no-warnings", "--no-check-certificate",
	}

	var cookieFiles []string
	if y.isYouTubeURL(urlStr) {
		var cookieErr error
		cookieFiles, cookieErr = cookies.GetCookieFiles()
		if cookieErr != nil {
			return nil, fmt.Errorf("load YouTube cookie files: %w", cookieErr)
		}
	}

	argsWithoutCookies := append(append([]string(nil), args...), "--", urlStr)
	argsWithCookies := make([][]string, 0, len(cookieFiles))
	for _, cookieFile := range cookieFiles {
		withCookie := append(append([]string(nil), args...), "--cookies", cookieFile)
		withCookie = append(withCookie, "--", urlStr)
		argsWithCookies = append(argsWithCookies, withCookie)
	}

	run := func(args []string) (string, string, error) {
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, "yt-dlp", args...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	stdoutText, stderrText, err := runYtDlpWithCookieFallback(
		ctx,
		run,
		func() {},
		argsWithCookies,
		argsWithoutCookies,
	)
	if err != nil {
		return nil, fmt.Errorf("metadata extraction failed: %w\n%s", err, stderrText)
	}

	trimmed := strings.TrimSpace(stdoutText)
	if trimmed == "" {
		return nil, errors.New("yt-dlp produced empty metadata")
	}

	lines := strings.Split(trimmed, "\n")
	if len(lines) > 1 {
		var info ytdlpInfo
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var entry ytdlpInfo
			if err := jsonv2.Unmarshal([]byte(line), &entry); err != nil {
				utils.Log.Debugf("YtDlp: skip bad entry: %v", err)
				continue
			}
			info.Entries = append(info.Entries, entry)
		}
		if len(info.Entries) == 0 {
			return nil, errors.New("no valid entries in playlist")
		}
		return &info, nil
	}

	var info ytdlpInfo
	if err := jsonv2.Unmarshal([]byte(lines[0]), &info); err != nil {
		return nil, fmt.Errorf("failed to parse metadata JSON: %w", err)
	}
	return &info, nil
}

func (y *YtdlpPlatform) toTrack(info *ytdlpInfo, video bool) *state.Track {
	if video && audioOnlyExtractors[strings.ToLower(info.Extractor)] {
		video = false
	}
	title := info.Title
	if title == "" {
		title = "Audio Stream"
	}
	return &state.Track{
		ID:       info.ID,
		Title:    title,
		Duration: int(info.Duration),
		Artwork:  info.Thumbnail,
		URL:      firstNonEmpty(info.OriginalURL, info.URL, info.DirectURL),
		Source:   PlatformYtDlp,
		Video:    video,
	}
}

func (y *YtdlpPlatform) isYouTubeURL(urlStr string) bool {
	for _, p := range ytURLPatterns {
		if p.MatchString(urlStr) {
			return true
		}
	}
	return false
}
