/*
 * ● 乂𝛆𝛐𝛈𝐌𝛖𝚜𝛊𝛓
 * ○ A high-performance engine for streaming music in Telegram voicechats.
 *
 * Copyright (C) 2026 TheTeamVivek
 *
 * This program is free software: you can redistribute it and/or modify it under the
 * terms of the GNU General Public License as published by the Free Software Foundation,
 * either version 3 of the License, or (at your option) any later version.
 */

package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"

	cookiefiles "xeonmusic/config/cookies"
	"xeonmusic/internal/database"
)

func RestorePrimaryCookies(encodedMasterKey string) error {
	data, err := database.LoadPrimaryCookieData()
	if err != nil {
		return err
	}
	if len(data.Cookie) == 0 && len(data.Links) == 0 {
		return nil
	}
	return restorePrimaryCookieData(encodedMasterKey, data)
}

func restorePrimaryCookieData(encodedMasterKey string, data database.PrimaryCookieData) error {
	masterKey, err := decodeMasterKey(encodedMasterKey)
	if err != nil {
		return fmt.Errorf("primary cookies require DASHBOARD_MASTER_KEY: %w", err)
	}
	key := deriveKey(masterKey, "board-secrets-v1")

	if len(data.Cookie) > 0 {
		contents, err := decryptSecret(key, data.Cookie)
		if err != nil {
			return fmt.Errorf("decrypt primary cookie: %w", err)
		}
		err = cookiefiles.ValidateCookieContents(contents)
		if err != nil {
			return fmt.Errorf("validate primary cookie: %w", err)
		}
		err = cookiefiles.SaveDashboardCookie(contents)
		if err != nil {
			return fmt.Errorf("restore primary cookie: %w", err)
		}
	}

	if len(data.Links) > 0 {
		plaintext, err := decryptSecret(key, data.Links)
		if err != nil {
			return fmt.Errorf("decrypt primary cookie links: %w", err)
		}
		var links []string
		err = json.Unmarshal(plaintext, &links)
		if err != nil {
			return fmt.Errorf("decode primary cookie links: %w", err)
		}
		err = cookiefiles.ValidateDashboardCookieLinks(links)
		if err != nil {
			return fmt.Errorf("validate primary cookie links: %w", err)
		}
		err = cookiefiles.SetDashboardCookieLinks(links)
		if err != nil {
			return fmt.Errorf("restore primary cookie links: %w", err)
		}
	}
	return nil
}

func encryptPrimaryCookieData(key, contents []byte) ([]byte, error) {
	if len(key) == 0 {
		return nil, errors.New("dashboard encryption key is unavailable")
	}
	return encryptSecret(key, contents)
}
