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
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const sessionLifetime = 7 * 24 * time.Hour

func decodeMasterKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("DASHBOARD_MASTER_KEY must be base64 encoded: %w", err)
	}
	if len(key) != 32 {
		return nil, errors.New("DASHBOARD_MASTER_KEY must decode to exactly 32 bytes")
	}
	return key, nil
}

func deriveKey(master []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, master)
	_, _ = mac.Write([]byte("xeonmusic-dashboard:" + purpose))
	return mac.Sum(nil)
}

func encryptSecret(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create encryption cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create encryption mode: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate encryption nonce: %w", err)
	}
	return append([]byte{1}, gcm.Seal(nonce, nonce, plaintext, nil)...), nil
}

func decryptSecret(key, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 || ciphertext[0] != 1 {
		return nil, errors.New("unsupported encrypted secret format")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create decryption cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create decryption mode: %w", err)
	}
	data := ciphertext[1:]
	if len(data) < gcm.NonceSize() {
		return nil, errors.New("encrypted secret is truncated")
	}
	nonce, encrypted := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, encrypted, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt stored secret: %w", err)
	}
	return plaintext, nil
}

func makeSession(key []byte, userID int64, expires time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString(
		[]byte(strconv.FormatInt(userID, 10) + ":" + strconv.FormatInt(expires.Unix(), 10)),
	)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + signature
}

func parseSession(key []byte, value string, now time.Time) (int64, bool) {
	payload, signature, ok := strings.Cut(value, ".")
	if !ok || payload == "" || signature == "" {
		return 0, false
	}
	provided, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return 0, false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(payload))
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return 0, false
	}

	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return 0, false
	}
	userText, expiryText, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return 0, false
	}
	userID, userErr := strconv.ParseInt(userText, 10, 64)
	expires, expiryErr := strconv.ParseInt(expiryText, 10, 64)
	if userErr != nil || expiryErr != nil || userID <= 0 || now.Unix() >= expires {
		return 0, false
	}
	return userID, true
}
