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

package cookies

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"xeonmusic/internal/utils"

	"xeonmusic/config"
)

const (
	dashboardCookieFile      = "dashboard-upload.txt"
	dashboardCookieLinksFile = "dashboard-links.json"
	dashboardCookieLinksDir  = "dashboard-links"
	maxCookieFileSize        = 2 << 20
	maxDashboardCookieLinks  = 10
)

var (
	cookieDir = "config/cookies"
	client    = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(request *http.Request, _ []*http.Request) error {
			host := request.URL.Hostname()
			if request.URL.Scheme != "https" ||
				(!strings.EqualFold(host, "batbin.me") && !strings.EqualFold(host, "www.batbin.me")) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	linkID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

func Initialize() {
	utils.Log.Debug("🔹 Initializing cookies...")

	for index, link := range strings.Fields(config.CookiesLink) {
		if err := downloadCookieFile(link, cookieDir); err != nil {
			utils.Log.Warnf("Failed to download environment cookie link %d: %v", index+1, err)
		}
	}
	links, err := dashboardCookieLinks()
	if err != nil {
		utils.Log.Warnf("Failed to read dashboard cookie links: %v", err)
		return
	}
	for index, link := range links {
		if err := downloadCookieFile(link, filepath.Join(cookieDir, dashboardCookieLinksDir)); err != nil {
			utils.Log.Warnf("Failed to download dashboard cookie link %d: %v", index+1, err)
		}
	}
}

func downloadCookieFile(link, directory string) error {
	id, _, err := parseBatbinCookieLink(link)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create cookie cache directory: %w", err)
	}

	request, err := http.NewRequest(http.MethodGet, "https://batbin.me/raw/"+id, nil)
	if err != nil {
		return errors.New("create remote cookie request")
	}
	resp, err := client.Do(request)
	if err != nil {
		return errors.New("remote cookie request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("remote cookie server returned status %d", resp.StatusCode)
	}
	contents, err := io.ReadAll(io.LimitReader(resp.Body, maxCookieFileSize+1))
	if err != nil {
		return errors.New("read remote cookie response")
	}
	if err := ValidateCookieContents(contents); err != nil {
		return fmt.Errorf("remote response is not a valid cookie file: %w", err)
	}
	return saveCookieFile(filepath.Join(directory, id+".txt"), contents)
}

func loadCookieFiles() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(cookieDir, "*.txt"))
	if err != nil {
		return nil, err
	}

	var filtered []string

	for _, f := range files {
		if filepath.Base(f) == "example.txt" {
			continue
		}
		filtered = append(filtered, f)
	}
	links, err := dashboardCookieLinks()
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		id, _, err := parseBatbinCookieLink(link)
		if err != nil {
			return nil, err
		}
		path := filepath.Join(cookieDir, dashboardCookieLinksDir, id+".txt")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			filtered = append(filtered, path)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("inspect dashboard cookie cache: %w", err)
		}
	}
	return filtered, nil
}

func GetRandomCookieFile() (string, error) {
	files, err := GetCookieFiles()
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		utils.Log.Warn("No cookie files available")
		return "", nil
	}
	return files[0], nil
}

// GetCookieFiles returns cookie files in preference order for retrying rejected cookies.
func GetCookieFiles() ([]string, error) {
	files, err := loadCookieFiles()
	if err != nil {
		utils.Log.Warnf("Failed to load cookie cache: %v", err)
		return nil, err
	}

	var preferred, dashboardLinks, fallbackFiles []string
	remoteDir := filepath.Clean(filepath.Join(cookieDir, dashboardCookieLinksDir))
	for _, file := range files {
		if filepath.Base(file) == dashboardCookieFile {
			preferred = append(preferred, file)
		} else if filepath.Clean(filepath.Dir(file)) == remoteDir {
			dashboardLinks = append(dashboardLinks, file)
		} else {
			fallbackFiles = append(fallbackFiles, file)
		}
	}
	rand.Shuffle(len(dashboardLinks), func(i, j int) {
		dashboardLinks[i], dashboardLinks[j] = dashboardLinks[j], dashboardLinks[i]
	})
	rand.Shuffle(len(fallbackFiles), func(i, j int) {
		fallbackFiles[i], fallbackFiles[j] = fallbackFiles[j], fallbackFiles[i]
	})
	ordered := make([]string, 0, len(files))
	ordered = append(ordered, preferred...)
	ordered = append(ordered, dashboardLinks...)
	ordered = append(ordered, fallbackFiles...)
	return ordered, nil
}

func AvailableCookieFileCount() (int, error) {
	files, err := loadCookieFiles()
	if err != nil {
		return 0, err
	}
	return len(files), nil
}

func DashboardCookieStatus() (bool, time.Time, error) {
	info, err := os.Stat(filepath.Join(cookieDir, dashboardCookieFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	if !info.Mode().IsRegular() {
		return false, time.Time{}, fmt.Errorf("dashboard cookie path is not a regular file")
	}
	return true, info.ModTime(), nil
}

func DashboardCookieLinksStatus() (bool, int, time.Time, error) {
	links, err := dashboardCookieLinks()
	if err != nil {
		return false, 0, time.Time{}, err
	}
	if len(links) == 0 {
		return false, 0, time.Time{}, nil
	}
	info, err := os.Stat(filepath.Join(cookieDir, dashboardCookieLinksFile))
	if err != nil {
		return false, 0, time.Time{}, fmt.Errorf("inspect dashboard cookie link settings: %w", err)
	}
	return true, len(links), info.ModTime(), nil
}

func ValidateDashboardCookieLinks(links []string) error {
	if len(links) == 0 {
		return errors.New("provide at least one HTTPS Batbin paste link")
	}
	if len(links) > maxDashboardCookieLinks {
		return fmt.Errorf("at most %d cookie links can be configured", maxDashboardCookieLinks)
	}
	seen := make(map[string]struct{}, len(links))
	for _, link := range links {
		id, _, err := parseBatbinCookieLink(link)
		if err != nil {
			return err
		}
		if _, exists := seen[id]; exists {
			return errors.New("duplicate Batbin cookie links are not allowed")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func SetDashboardCookieLinks(links []string) error {
	if err := ValidateDashboardCookieLinks(links); err != nil {
		return err
	}
	oldLinks, err := dashboardCookieLinks()
	if err != nil {
		return err
	}
	canonical := make([]string, 0, len(links))
	for _, link := range links {
		_, normalized, err := parseBatbinCookieLink(link)
		if err != nil {
			return err
		}
		canonical = append(canonical, normalized)
	}

	directory := filepath.Join(cookieDir, dashboardCookieLinksDir)
	for index, link := range canonical {
		if err := downloadCookieFile(link, directory); err != nil {
			return fmt.Errorf("cookie link %d could not be downloaded and validated: %w", index+1, err)
		}
	}
	if err := writeDashboardCookieLinks(canonical); err != nil {
		return err
	}
	activeIDs := make(map[string]struct{}, len(canonical))
	for _, link := range canonical {
		id, _, _ := parseBatbinCookieLink(link)
		activeIDs[id] = struct{}{}
	}
	for index, link := range oldLinks {
		id, _, err := parseBatbinCookieLink(link)
		if err != nil {
			continue
		}
		if _, active := activeIDs[id]; active {
			continue
		}
		path := filepath.Join(cookieDir, dashboardCookieLinksDir, id+".txt")
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			utils.Log.Warnf("Failed to remove replaced dashboard cookie cache %d: %v", index+1, err)
		}
	}
	return nil
}

func ClearDashboardCookieLinks() error {
	links, err := dashboardCookieLinks()
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(cookieDir, dashboardCookieLinksFile)
	if err := os.Remove(settingsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove dashboard cookie link settings: %w", err)
	}
	for _, link := range links {
		id, _, err := parseBatbinCookieLink(link)
		if err != nil {
			return err
		}
		path := filepath.Join(cookieDir, dashboardCookieLinksDir, id+".txt")
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove cached dashboard cookie file: %w", err)
		}
	}
	return nil
}

func SaveDashboardCookie(contents []byte) error {
	if err := ValidateCookieContents(contents); err != nil {
		return err
	}
	if err := os.MkdirAll(cookieDir, 0o700); err != nil {
		return fmt.Errorf("create cookie directory: %w", err)
	}
	return saveCookieFile(filepath.Join(cookieDir, dashboardCookieFile), contents)
}

func ClearDashboardCookie() error {
	err := os.Remove(filepath.Join(cookieDir, dashboardCookieFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("remove dashboard cookie file: %w", err)
	}
	return nil
}

func ValidateCookieContents(contents []byte) error {
	if len(strings.TrimSpace(string(contents))) == 0 {
		return errors.New("cookie file cannot be empty")
	}
	if len(contents) > maxCookieFileSize {
		return errors.New("cookie file must be at most 2 MiB")
	}
	if !utf8.Valid(contents) {
		return errors.New("cookie file must contain valid text")
	}
	found := false
	lines := strings.Split(strings.ReplaceAll(string(contents), "\r\n", "\n"), "\n")
	for _, line := range lines {
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		if len(strings.Split(line, "\t")) < 7 {
			return errors.New("cookie file must use Netscape format with tab-separated cookie rows")
		}
		found = true
	}
	if !found {
		return errors.New("cookie file must contain at least one Netscape-format cookie")
	}
	return nil
}

func dashboardCookieLinks() ([]string, error) {
	contents, err := os.ReadFile(filepath.Join(cookieDir, dashboardCookieLinksFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dashboard cookie link settings: %w", err)
	}
	var links []string
	if err := json.Unmarshal(contents, &links); err != nil {
		return nil, fmt.Errorf("decode dashboard cookie link settings: %w", err)
	}
	if len(links) == 0 {
		return nil, nil
	}
	if err := ValidateDashboardCookieLinks(links); err != nil {
		return nil, fmt.Errorf("validate dashboard cookie link settings: %w", err)
	}
	return links, nil
}

func parseBatbinCookieLink(value string) (string, string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", errors.New("cookie link cannot be empty")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", "", errors.New("provide an HTTPS Batbin paste link")
	}
	var id string
	if parsed.Scheme == "" && parsed.Host == "" && !strings.Contains(value, "/") {
		id = value
	} else {
		if parsed.Scheme != "https" ||
			(!strings.EqualFold(parsed.Hostname(), "batbin.me") && !strings.EqualFold(parsed.Hostname(), "www.batbin.me")) ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", "", errors.New("only HTTPS Batbin paste links are supported")
		}
		id = strings.Trim(parsed.EscapedPath(), "/")
		id = strings.TrimPrefix(id, "raw/")
		if strings.Contains(id, "/") {
			return "", "", errors.New("Batbin link must contain one paste ID")
		}
	}
	if !linkID.MatchString(id) {
		return "", "", errors.New("Batbin paste ID contains unsupported characters")
	}
	return id, "https://batbin.me/" + id, nil
}

func writeDashboardCookieLinks(links []string) error {
	if err := os.MkdirAll(cookieDir, 0o700); err != nil {
		return fmt.Errorf("create cookie directory: %w", err)
	}
	contents, err := json.Marshal(links)
	if err != nil {
		return fmt.Errorf("encode dashboard cookie links: %w", err)
	}
	temp, err := os.CreateTemp(cookieDir, ".dashboard-links-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary cookie link settings: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("restrict cookie link settings permissions: %w", err)
	}
	if _, err := temp.Write(contents); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write cookie link settings: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync cookie link settings: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close cookie link settings: %w", err)
	}
	if err := os.Rename(tempPath, filepath.Join(cookieDir, dashboardCookieLinksFile)); err != nil {
		return fmt.Errorf("activate cookie link settings: %w", err)
	}
	return nil
}

func saveCookieFile(path string, contents []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create cookie file directory: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".cookie-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary cookie file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("restrict cookie file permissions: %w", err)
	}
	if _, err := temp.Write(contents); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write cookie file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync cookie file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close cookie file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("activate cookie file: %w", err)
	}
	return nil
}
