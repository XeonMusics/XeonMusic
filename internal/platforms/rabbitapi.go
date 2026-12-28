/*
 * ● 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓
 * ○ A high-performance engine for streaming music in Telegram voicechats.
 *
 * Copyright (C) 2026 TheTeamVivek
 *
 * This program is free software: you can redistribute it and/or modify it under the
 * terms of the GNU General Public License as published by the Free Software
 * Foundation, either version 3 of the License, or (at your option) any later
 * version.
 */

package platforms

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	td "github.com/AshokShau/gotdbot"

	"xeonmusic/config"
	state "xeonmusic/internal/core/models"
)

const PlatformRabbitAPI state.PlatformName = "RabbitAPI"

type RabbitAPIPlatform struct{}

type rabbitAPITrack struct {
	Title     string          `json:"title"`
	Thumbnail string          `json:"thumbnail"`
	Duration  json.RawMessage `json:"duration"`
	URL       string          `json:"url"`
	MP3       string          `json:"mp3"`
	Audio     string          `json:"audio"`
	Download  string          `json:"download"`
}

func init() {
	Register(&RabbitAPIPlatform{})
}

func (r *RabbitAPIPlatform) Name() state.PlatformName { return PlatformRabbitAPI }
func (r *RabbitAPIPlatform) Priority() int            { return 85 }

func rabbitConfigured() bool {
	return config.RabbitAPIURL != "" && config.RabbitAPIKey != ""
}

func (r *RabbitAPIPlatform) CanGet(query string) bool {
	query = strings.TrimSpace(query)
	return rabbitConfigured() && query != "" && !strings.Contains(query, "://")
}

func (r *RabbitAPIPlatform) Get(query string, _ bool) ([]*state.Track, error) {
	raw, err := rabbitAPIRequest(context.Background(), "/api/play", "q", query)
	if err != nil {
		return nil, err
	}

	apiTrack, err := decodeRabbitAPITrack(raw)
	if err != nil {
		return nil, err
	}
	mediaURL := apiTrack.mediaURL()
	if err := validateRabbitMediaURL(mediaURL); err != nil {
		return nil, err
	}

	title := strings.TrimSpace(apiTrack.Title)
	if title == "" {
		title = strings.TrimSpace(query)
	}
	return []*state.Track{{
		ID:       rabbitTrackID(mediaURL),
		Title:    title,
		Duration: rabbitDuration(apiTrack.Duration),
		Artwork:  apiTrack.Thumbnail,
		URL:      mediaURL,
		Source:   PlatformRabbitAPI,
	}}, nil
}

func (r *RabbitAPIPlatform) CanDownload(source state.PlatformName) bool {
	return rabbitConfigured() && (source == PlatformRabbitAPI || source == PlatformYouTube)
}

func (r *RabbitAPIPlatform) Download(
	ctx context.Context,
	track *state.Track,
	_ *td.Message,
) (string, error) {
	if track.Video {
		return "", errors.New("Rabbit API provides audio only")
	}

	path := trackPath(track, ".mp3")
	if fileExists(path) {
		return path, nil
	}

	mediaURL := track.URL
	if track.Source == PlatformYouTube {
		raw, err := rabbitAPIRequest(ctx, "/api/song", "url", track.URL)
		if err != nil {
			return "", err
		}
		apiTrack, err := decodeRabbitAPITrack(raw)
		if err != nil {
			return "", err
		}
		mediaURL = apiTrack.mediaURL()
	}
	if err := validateRabbitMediaURL(mediaURL); err != nil {
		return "", err
	}

	if err := downloadURLToFile(ctx, mediaURL, path); err != nil {
		return "", err
	}
	if !fileExists(path) {
		return "", errors.New("Rabbit API returned an empty audio file")
	}
	return path, nil
}

func rabbitAPIRequest(ctx context.Context, endpoint, queryName, queryValue string) ([]byte, error) {
	apiURL, err := rabbitRequestURL(
		config.RabbitAPIURL,
		endpoint,
		queryName,
		queryValue,
		config.RabbitAPIKeyParam,
		config.RabbitAPIKey,
	)
	if err != nil {
		return nil, err
	}

	request := rc.R()
	if ctx != nil {
		request.SetContext(ctx)
	}
	response, err := request.Get(apiURL)
	if err != nil {
		if isDownloadCancelled(err) || (ctx != nil && ctx.Err() != nil) {
			return nil, context.Canceled
		}
		return nil, sanitizeRabbitAPIError(fmt.Errorf("Rabbit API request failed: %w", err))
	}
	defer response.Body.Close()
	if response.IsStatusFailure() {
		return nil, sanitizeRabbitAPIError(
			fmt.Errorf("Rabbit API returned %d: %s", response.StatusCode(), response.String()),
		)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read Rabbit API response: %w", err)
	}
	return body, nil
}

func rabbitRequestURL(baseURL, endpoint, queryName, queryValue, keyParam, key string) (string, error) {
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", errors.New("RABBIT_API_URL must be an absolute URL")
	}
	base.Path = strings.TrimRight(base.Path, "/") + endpoint
	query := base.Query()
	query.Set(queryName, queryValue)
	query.Set(keyParam, key)
	base.RawQuery = query.Encode()
	return base.String(), nil
}

func sanitizeRabbitAPIError(err error) error {
	if err == nil || config.RabbitAPIKey == "" {
		return err
	}
	safe := sanitizeAPIError(err, config.RabbitAPIKey).Error()
	safe = strings.ReplaceAll(safe, url.QueryEscape(config.RabbitAPIKey), "***REDACTED***")
	return errors.New(safe)
}

func decodeRabbitAPITrack(raw []byte) (*rabbitAPITrack, error) {
	var envelope struct {
		Response struct {
			Result json.RawMessage `json:"result"`
		} `json:"response"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("invalid Rabbit API response: %w", err)
	}

	result := bytes.TrimSpace(envelope.Response.Result)
	if len(result) == 0 || string(result) == "null" {
		result = bytes.TrimSpace(envelope.Result)
	}
	if len(result) == 0 || string(result) == "null" {
		return nil, errors.New("Rabbit API response has no result")
	}

	if result[0] == '[' {
		var results []json.RawMessage
		if err := json.Unmarshal(result, &results); err != nil {
			return nil, fmt.Errorf("invalid Rabbit API results: %w", err)
		}
		if len(results) == 0 {
			return nil, errors.New("Rabbit API returned no tracks")
		}
		result = results[0]
	}

	var track rabbitAPITrack
	if err := json.Unmarshal(result, &track); err != nil {
		return nil, fmt.Errorf("invalid Rabbit API track: %w", err)
	}
	if track.mediaURL() == "" {
		return nil, errors.New("Rabbit API result contains no audio URL")
	}
	return &track, nil
}

func (t *rabbitAPITrack) mediaURL() string {
	return firstNonEmpty(
		strings.TrimSpace(t.MP3),
		strings.TrimSpace(t.Audio),
		strings.TrimSpace(t.Download),
		strings.TrimSpace(t.URL),
	)
}

func rabbitDuration(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var seconds float64
	if err := json.Unmarshal(raw, &seconds); err == nil && seconds > 0 {
		return int(seconds)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(text)); err == nil && seconds > 0 {
		return seconds
	}
	return 0
}

func rabbitTrackID(mediaURL string) string {
	sum := sha256.Sum256([]byte(mediaURL))
	return "rabbit_" + hex.EncodeToString(sum[:8])
}

func validateRabbitMediaURL(raw string) error {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return errors.New("Rabbit API returned an invalid audio URL")
	}
	return nil
}
