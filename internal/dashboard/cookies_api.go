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
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	cookiefiles "xeonmusic/config/cookies"
	"xeonmusic/internal/database"
)

const maxCookieFileSize = 2 << 20

func (s *Server) getPrimaryCookies(w http.ResponseWriter, r *http.Request) {
	configured, updatedAt, err := cookiefiles.DashboardCookieStatus()
	if err != nil {
		writeInternalError(w, "read dashboard cookie status", err)
		return
	}
	hasRemoteLinks, linkCount, linksUpdatedAt, err := cookiefiles.DashboardCookieLinksStatus()
	if err != nil {
		writeInternalError(w, "read dashboard cookie link status", err)
		return
	}
	availableCookieCount, err := cookiefiles.AvailableCookieFileCount()
	if err != nil {
		writeInternalError(w, "read available cookie file count", err)
		return
	}
	result := map[string]any{
		"has_cookies":            configured,
		"has_remote_links":       hasRemoteLinks,
		"remote_link_count":      linkCount,
		"available_cookie_count": availableCookieCount,
	}
	if configured {
		result["updated_at"] = updatedAt.UTC().Format(time.RFC3339)
	}
	if hasRemoteLinks {
		result["remote_links_updated_at"] = linksUpdatedAt.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) savePrimaryCookies(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCookieFileSize+(128<<10))
	file, _, err := r.FormFile("cookie_file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "cookie file must be at most 2 MiB")
			return
		}
		writeJSONInputError(w, err, "provide a Netscape-format cookie file")
		return
	}
	defer file.Close()
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	contents, err := io.ReadAll(io.LimitReader(file, maxCookieFileSize+1))
	if err != nil {
		writeJSONInputError(w, err, "read cookie file")
		return
	}
	if len(contents) > maxCookieFileSize {
		writeError(w, http.StatusRequestEntityTooLarge, "cookie file must be at most 2 MiB")
		return
	}
	if err := validateCookieFile(string(contents)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := cookiefiles.SaveDashboardCookie(contents); err != nil {
		writeInternalError(w, "save dashboard cookie file", err)
		return
	}
	if s.services.SavePrimaryCookie == nil {
		writeError(w, http.StatusServiceUnavailable, "primary cookie storage is unavailable")
		return
	}
	encrypted, err := encryptPrimaryCookieData(s.encryptionKey, contents)
	if err != nil {
		writeInternalError(w, "encrypt primary cookie", err)
		return
	}
	if err := s.services.SavePrimaryCookie(encrypted); err != nil {
		writeInternalError(w, "persist primary cookie", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"has_cookies": true})
}

func (s *Server) clearPrimaryCookies(w http.ResponseWriter, r *http.Request) {
	if s.services.ClearPrimaryCookie == nil {
		writeError(w, http.StatusServiceUnavailable, "primary cookie storage is unavailable")
		return
	}
	if err := cookiefiles.ClearDashboardCookie(); err != nil {
		writeInternalError(w, "clear dashboard cookie file", err)
		return
	}
	if err := s.services.ClearPrimaryCookie(); err != nil {
		writeInternalError(w, "clear persisted primary cookie", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) savePrimaryCookieLinks(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Links string `json:"links"`
	}
	if err := readJSON(w, r, 16*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide one or more Batbin cookie links")
		return
	}
	links := strings.Fields(input.Links)
	if err := cookiefiles.ValidateDashboardCookieLinks(links); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := cookiefiles.SetDashboardCookieLinks(links); err != nil {
		writeInternalError(w, "download and validate dashboard cookie links", err)
		return
	}
	if s.services.SaveCookieLinks == nil {
		writeError(w, http.StatusServiceUnavailable, "primary cookie link storage is unavailable")
		return
	}
	encoded, err := json.Marshal(links)
	if err != nil {
		writeInternalError(w, "encode primary cookie links", err)
		return
	}
	encrypted, err := encryptPrimaryCookieData(s.encryptionKey, encoded)
	if err != nil {
		writeInternalError(w, "encrypt primary cookie links", err)
		return
	}
	err = s.services.SaveCookieLinks(encrypted)
	if err != nil {
		writeInternalError(w, "persist primary cookie links", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"has_remote_links":  true,
		"remote_link_count": len(links),
	})
}

func (s *Server) clearPrimaryCookieLinks(w http.ResponseWriter, _ *http.Request) {
	if s.services.ClearCookieLinks == nil {
		writeError(w, http.StatusServiceUnavailable, "primary cookie link storage is unavailable")
		return
	}
	if err := cookiefiles.ClearDashboardCookieLinks(); err != nil {
		writeInternalError(w, "clear dashboard cookie links", err)
		return
	}
	if err := s.services.ClearCookieLinks(); err != nil {
		writeInternalError(w, "clear persisted primary cookie links", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) saveCookies(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if err := readJSON(w, r, maxCookieFileSize+4096, &input); err != nil {
		writeJSONInputError(w, err, "provide a Netscape-format cookie file")
		return
	}
	if err := validateCookieFile(input.Content); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	encrypted, err := encryptSecret(s.encryptionKey, []byte(input.Content))
	if err != nil {
		writeInternalError(w, "encrypt board cookies", err)
		return
	}
	if err := database.SaveManagedBoardCookies(board.OwnerID, board.ID, encrypted); err != nil {
		writeInternalError(w, "save board cookies", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"has_cookies": true})
}

func (s *Server) clearCookies(w http.ResponseWriter, r *http.Request) {
	board, ok := s.boardFromRequest(w, r)
	if !ok {
		return
	}
	if err := database.SaveManagedBoardCookies(board.OwnerID, board.ID, nil); err != nil {
		writeInternalError(w, "clear board cookies", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateCookieFile(contents string) error {
	return cookiefiles.ValidateCookieContents([]byte(contents))
}
