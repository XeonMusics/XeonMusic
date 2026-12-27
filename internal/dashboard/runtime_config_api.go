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
	"errors"
	"fmt"
	"net/http"
	"time"

	"xeonmusic/config"
	"xeonmusic/internal/database"
	"xeonmusic/internal/utils"
)

type runtimeConfigResponse struct {
	Settings       []config.RuntimeSetting `json:"settings"`
	RestartPending bool                    `json:"restart_pending"`
}

func LoadRuntimeConfigOverrides(encodedMasterKey string) (map[string]string, error) {
	encrypted, err := database.RuntimeConfigOverrides()
	if err != nil {
		return nil, err
	}
	if len(encrypted) == 0 {
		return map[string]string{}, nil
	}
	masterKey, err := decodeMasterKey(encodedMasterKey)
	if err != nil {
		return nil, fmt.Errorf("runtime config overrides require DASHBOARD_MASTER_KEY: %w", err)
	}
	key := deriveKey(masterKey, "runtime-config-v1")
	overrides := make(map[string]string, len(encrypted))
	for name, ciphertext := range encrypted {
		if !config.IsRuntimeSetting(name) {
			return nil, fmt.Errorf("stored runtime config contains unsupported key %q", name)
		}
		plaintext, err := decryptSecret(key, ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt stored runtime config %q: %w", name, err)
		}
		value, err := config.ValidateRuntimeOverride(name, string(plaintext))
		if err != nil {
			return nil, fmt.Errorf("validate stored runtime config %q: %w", name, err)
		}
		overrides[name] = value
	}
	return overrides, nil
}

func (s *Server) readRuntimeConfigOverrides() (map[string]string, error) {
	if s.services.ReadRuntimeConfig == nil {
		return nil, errors.New("runtime config storage is unavailable")
	}
	encrypted, err := s.services.ReadRuntimeConfig()
	if err != nil {
		return nil, err
	}
	overrides := make(map[string]string, len(encrypted))
	for name, ciphertext := range encrypted {
		if !config.IsRuntimeSetting(name) {
			return nil, fmt.Errorf("stored runtime config contains unsupported key %q", name)
		}
		plaintext, err := decryptSecret(s.configKey, ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt stored runtime config %q: %w", name, err)
		}
		value, err := config.ValidateRuntimeOverride(name, string(plaintext))
		if err != nil {
			return nil, fmt.Errorf("validate stored runtime config %q: %w", name, err)
		}
		overrides[name] = value
	}
	return overrides, nil
}

func (s *Server) getRuntimeConfig(w http.ResponseWriter, _ *http.Request) {
	overrides, err := s.readRuntimeConfigOverrides()
	if err != nil {
		writeInternalError(w, "read runtime config", err)
		return
	}
	writeJSON(w, http.StatusOK, runtimeConfigResponse{
		Settings:       config.RuntimeSettings(overrides),
		RestartPending: s.configRestartPending.Load(),
	})
}

func (s *Server) saveRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	if s.services.SaveRuntimeConfig == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config storage is unavailable")
		return
	}
	var input struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := readJSON(w, r, 8*1024, &input); err != nil {
		writeJSONInputError(w, err, "provide a runtime config key and value")
		return
	}
	value, err := config.ValidateRuntimeOverride(input.Key, input.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	encrypted, err := encryptSecret(s.configKey, []byte(value))
	if err != nil {
		writeInternalError(w, "encrypt runtime config value", err)
		return
	}
	if err := s.services.SaveRuntimeConfig(input.Key, encrypted); err != nil {
		writeInternalError(w, "save runtime config override", err)
		return
	}
	s.configRestartPending.Store(true)
	writeJSON(w, http.StatusOK, map[string]bool{
		"saved":            true,
		"restart_required": true,
	})
}

func (s *Server) resetRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !config.IsRuntimeSetting(key) {
		writeError(w, http.StatusBadRequest, "key is not dashboard-editable")
		return
	}
	if s.services.DeleteRuntimeConfig == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config storage is unavailable")
		return
	}
	if err := s.services.DeleteRuntimeConfig(key); err != nil {
		writeInternalError(w, "reset runtime config override", err)
		return
	}
	s.configRestartPending.Store(true)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) restartForRuntimeConfig(w http.ResponseWriter, _ *http.Request) {
	if !s.configRestartPending.Load() {
		writeError(w, http.StatusConflict, "there are no saved config changes to apply")
		return
	}
	if s.services.RequestRestart == nil {
		writeError(w, http.StatusServiceUnavailable, "controlled restart is unavailable")
		return
	}
	if !s.restartInProgress.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "a restart is already in progress")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": "restart_requested",
	})
	time.AfterFunc(500*time.Millisecond, func() {
		if err := s.services.RequestRestart(); err != nil {
			s.restartInProgress.Store(false)
			utils.Log.Errorf("dashboard: failed to request runtime config restart: %v", err)
		}
	})
}
