package dashboard

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"xeonmusic/internal/database"
	"xeonmusic/internal/utils"
)

const (
	maxAudioUploadSize = 50 << 20
)

func (s *Server) getAudioDeliveryChannel(w http.ResponseWriter, _ *http.Request) {
	channelID, err := database.GetAudioDeliveryChannelID()
	if err != nil {
		writeInternalError(w, "read audio delivery channel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"channel_id": channelID,
		"configured": channelID < 0,
	})
}

func (s *Server) saveAudioDeliveryChannel(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ChannelID int64 `json:"channel_id"`
	}
	if err := readJSON(w, r, 4*1024, &request); err != nil {
		writeJSONInputError(w, err, "invalid channel configuration")
		return
	}
	if request.ChannelID >= 0 {
		writeError(w, http.StatusBadRequest, "enter a negative Telegram channel ID")
		return
	}
	if s.services.ValidateAudioChannel == nil {
		writeError(w, http.StatusServiceUnavailable, "Telegram channel validation is unavailable")
		return
	}
	if err := s.services.ValidateAudioChannel(request.ChannelID); err != nil {
		writeError(w, http.StatusBadRequest, "the bot cannot post audio to that channel")
		return
	}
	if err := database.SetAudioDeliveryChannelID(request.ChannelID); err != nil {
		writeInternalError(w, "save audio delivery channel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"channel_id": request.ChannelID,
		"configured": true,
	})
}

func (s *Server) listAudioDeliveries(w http.ResponseWriter, _ *http.Request) {
	items, err := database.ListAudioDeliveries(25)
	if err != nil {
		writeInternalError(w, "list audio deliveries", err)
		return
	}
	counts, err := database.AudioDeliveryCounts()
	if err != nil {
		writeInternalError(w, "read audio delivery statistics", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts})
}

func (s *Server) getAudioDelivery(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("deliveryID")
	if !validAudioRequestID(id) {
		writeError(w, http.StatusBadRequest, "invalid audio delivery ID")
		return
	}
	delivery, err := database.GetAudioDelivery(id)
	if err != nil {
		writeInternalError(w, "read audio delivery", err)
		return
	}
	if delivery == nil {
		writeError(w, http.StatusNotFound, "audio delivery not found")
		return
	}
	writeJSON(w, http.StatusOK, delivery)
}

func (s *Server) uploadAudioDelivery(w http.ResponseWriter, r *http.Request) {
	if s.services.DeliverAudio == nil {
		writeError(w, http.StatusServiceUnavailable, "Telegram audio delivery is unavailable")
		return
	}
	channelID, err := database.GetAudioDeliveryChannelID()
	if err != nil {
		writeInternalError(w, "read audio delivery channel", err)
		return
	}
	if channelID >= 0 {
		writeError(w, http.StatusConflict, "configure a Telegram channel before uploading audio")
		return
	}
	if s.services.ValidateAudioChannel == nil {
		writeError(w, http.StatusServiceUnavailable, "Telegram channel validation is unavailable")
		return
	}
	if err := s.services.ValidateAudioChannel(channelID); err != nil {
		writeError(w, http.StatusConflict, "the bot can no longer post to the configured channel")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAudioUploadSize+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "audio upload exceeds the 50 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid multipart audio upload")
		}
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if r.FormValue("rights_confirmed") != "true" {
		writeError(w, http.StatusBadRequest, "confirm that you own or are licensed to distribute this audio")
		return
	}
	requestID := strings.TrimSpace(r.FormValue("request_id"))
	if !validAudioRequestID(requestID) {
		writeError(w, http.StatusBadRequest, "invalid upload request ID")
		return
	}
	file, header, err := r.FormFile("audio_file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "choose an MP3 audio file")
		return
	}
	defer file.Close()
	if header.Size <= 0 {
		writeError(w, http.StatusBadRequest, "audio file is empty")
		return
	}
	if header.Size > maxAudioUploadSize {
		writeError(w, http.StatusRequestEntityTooLarge, "audio upload exceeds the 50 MiB limit")
		return
	}
	fileName := uploadedAudioFileName(header.Filename)
	if strings.ToLower(filepath.Ext(fileName)) != ".mp3" {
		writeError(w, http.StatusBadRequest, "only MP3 audio files are accepted")
		return
	}
	title, performer, err := audioMetadata(r.FormValue("title"), r.FormValue("performer"), fileName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	temp, err := os.CreateTemp("", "xeonmusic-audio-*.mp3")
	if err != nil {
		writeInternalError(w, "create temporary audio file", err)
		return
	}
	path := temp.Name()
	keepFile := false
	defer func() {
		if !keepFile {
			_ = os.Remove(path)
		}
	}()
	size, err := io.Copy(temp, io.LimitReader(file, maxAudioUploadSize+1))
	if err != nil {
		_ = temp.Close()
		writeInternalError(w, "save uploaded audio", err)
		return
	}
	if size == 0 {
		_ = temp.Close()
		writeError(w, http.StatusBadRequest, "audio file is empty")
		return
	}
	if size > maxAudioUploadSize {
		_ = temp.Close()
		writeError(w, http.StatusRequestEntityTooLarge, "audio upload exceeds the 50 MiB limit")
		return
	}
	if err := temp.Close(); err != nil {
		writeInternalError(w, "close temporary audio file", err)
		return
	}
	if err := validateMP3File(path); err != nil {
		writeError(w, http.StatusBadRequest, "the uploaded file is not a valid MP3 audio file")
		return
	}

	now := time.Now().UTC()
	delivery := &database.AudioDelivery{
		ID:        requestID,
		ChannelID: channelID,
		Title:     title,
		Performer: performer,
		FileName:  fileName,
		FileSize:  size,
		Status:    "queued",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := database.CreateAudioDelivery(delivery); err != nil {
		if errors.Is(err, database.ErrAudioDeliveryExists) {
			existing, getErr := database.GetAudioDelivery(requestID)
			if getErr != nil {
				writeInternalError(w, "read existing audio delivery", getErr)
				return
			}
			if existing != nil {
				writeJSON(w, http.StatusOK, existing)
				return
			}
		}
		writeInternalError(w, "queue audio delivery", err)
		return
	}
	keepFile = true
	response := *delivery
	go s.runAudioDelivery(delivery, path)
	writeJSON(w, http.StatusAccepted, &response)
}

func (s *Server) runAudioDelivery(delivery *database.AudioDelivery, path string) {
	defer func() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			utils.Log.Warnf("dashboard: remove temporary audio for %s: %v", delivery.ID, err)
		}
	}()
	delivery.Status = "sending"
	delivery.UpdatedAt = time.Now().UTC()
	if err := database.UpdateAudioDelivery(delivery); err != nil {
		utils.Log.Errorf("dashboard: mark audio delivery %s as sending: %v", delivery.ID, err)
		return
	}

	messageID, err := s.services.DeliverAudio(delivery.ChannelID, path, delivery.Title, delivery.Performer)
	if err != nil || messageID <= 0 {
		if err == nil {
			err = errors.New("Telegram returned no message ID")
		}
		delivery.Status = "delivery_uncertain"
		delivery.Error = limitText(safeTelegramError(err), 300)
		delivery.UpdatedAt = time.Now().UTC()
		if saveErr := database.UpdateAudioDelivery(delivery); saveErr != nil {
			utils.Log.Errorf("dashboard: save uncertain audio delivery %s: %v", delivery.ID, saveErr)
		}
		utils.Log.Errorf("dashboard: Telegram audio delivery %s outcome uncertain: %v", delivery.ID, err)
		return
	}

	delivery.Status = "sent"
	delivery.TelegramMessageID = messageID
	delivery.Error = ""
	delivery.UpdatedAt = time.Now().UTC()
	if err := database.UpdateAudioDelivery(delivery); err != nil {
		utils.Log.Errorf("dashboard: save successful audio delivery %s: %v", delivery.ID, err)
		return
	}
	utils.Log.Infof("dashboard: delivered audio request %s to channel %d as message %d",
		delivery.ID, delivery.ChannelID, messageID)
}

func validAudioRequestID(id string) bool {
	if len(id) < 16 || len(id) > 64 {
		return false
	}
	for _, char := range id {
		if !(char >= 'a' && char <= 'z') &&
			!(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') &&
			char != '-' && char != '_' {
			return false
		}
	}
	return true
}

func audioMetadata(title, performer, filename string) (string, string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = strings.TrimSuffix(uploadedAudioFileName(filename), filepath.Ext(filename))
	}
	performer = strings.TrimSpace(performer)
	for _, field := range []struct{ label, value string }{
		{label: "title", value: title},
		{label: "performer", value: performer},
	} {
		label, value := field.label, field.value
		if utf8.RuneCountInString(value) > 64 {
			return "", "", fmt.Errorf("audio %s must be at most 64 characters", label)
		}
		for _, char := range value {
			if unicode.IsControl(char) {
				return "", "", fmt.Errorf("audio %s contains unsupported control characters", label)
			}
		}
	}
	if title == "" {
		return "", "", errors.New("enter an audio title")
	}
	return title, performer, nil
}

func uploadedAudioFileName(filename string) string {
	return filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
}

func validateMP3File(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := make([]byte, 10)
	n, err := file.Read(header)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if n >= 3 && string(header[:3]) == "ID3" {
		if n < 10 {
			return errors.New("incomplete ID3 header")
		}
		for _, sizeByte := range header[6:10] {
			if sizeByte&0x80 != 0 {
				return errors.New("invalid ID3 size")
			}
		}
		tagSize := int64(header[6]&0x7f)<<21 |
			int64(header[7]&0x7f)<<14 |
			int64(header[8]&0x7f)<<7 |
			int64(header[9]&0x7f)
		offset := int64(10) + tagSize
		if header[5]&0x10 != 0 {
			offset += 10
		}
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	} else if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	audio := make([]byte, 4096)
	n, err = file.Read(audio)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if !hasMPEGFrame(audio[:n]) {
		return errors.New("MP3 signature not found")
	}
	return nil
}

func isMP3Data(data []byte) bool {
	if len(data) >= 10 && string(data[:3]) == "ID3" {
		for _, sizeByte := range data[6:10] {
			if sizeByte&0x80 != 0 {
				return false
			}
		}
		offset := 10 + (int(data[6]&0x7f)<<21 |
			int(data[7]&0x7f)<<14 |
			int(data[8]&0x7f)<<7 |
			int(data[9]&0x7f))
		if data[5]&0x10 != 0 {
			offset += 10
		}
		if offset >= len(data) {
			return false
		}
		return hasMPEGFrame(data[offset:])
	}
	return hasMPEGFrame(data)
}

func hasMPEGFrame(data []byte) bool {
	for i := 0; i+2 < len(data); i++ {
		if data[i] == 0xff && data[i+1]&0xe0 == 0xe0 {
			version := (data[i+1] >> 3) & 0x03
			layer := (data[i+1] >> 1) & 0x03
			bitrate := (data[i+2] >> 4) & 0x0f
			sampleRate := (data[i+2] >> 2) & 0x03
			if version != 0x01 && layer != 0 && bitrate != 0x0f && sampleRate != 0x03 {
				return true
			}
		}
	}
	return false
}
