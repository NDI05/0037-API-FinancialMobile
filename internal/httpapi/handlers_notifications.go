package httpapi

import (
	"errors"
	"net/http"

	"github.com/pam/recap/backend-go/internal/store"
)

type notificationPreferencesJSON struct {
	Enabled       bool   `json:"enabled"`
	NoticeVersion string `json:"noticeVersion"`
	UpdatedAt     any    `json:"updatedAt"`
}

func notificationPreferencesJSONFrom(prefs store.NotificationPreferences) notificationPreferencesJSON {
	var updatedAt any
	if !prefs.UpdatedAt.IsZero() {
		updatedAt = prefs.UpdatedAt
	}
	return notificationPreferencesJSON{Enabled: prefs.Enabled, NoticeVersion: prefs.NoticeVersion,
		UpdatedAt: updatedAt}
}

func (s *Server) getNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	prefs, err := s.Store.GetNotificationPreferences(r.Context(), info.OwnerID)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notificationPreferencesJSONFrom(prefs))
}

type notificationPreferencesRequest struct {
	Enabled       bool   `json:"enabled"`
	NoticeVersion string `json:"noticeVersion"`
}

func (s *Server) putNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	var body notificationPreferencesRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	info, _ := authFrom(r)
	prefs, err := s.Store.UpsertNotificationPreferences(r.Context(), info.OwnerID, body.Enabled,
		body.NoticeVersion, s.Now())
	if err != nil {
		s.writeNotificationError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notificationPreferencesJSONFrom(prefs))
}

type deviceRegistrationJSON struct {
	DeviceID     string `json:"deviceId"`
	InstallID    string `json:"installId"`
	Platform     string `json:"platform"`
	HasPushToken bool   `json:"hasPushToken"`
	ActiveAt     any    `json:"activeAt"`
	RevokedAt    any    `json:"revokedAt"`
}

func deviceJSONFrom(device store.DeviceRegistration) deviceRegistrationJSON {
	var revokedAt any
	if device.RevokedAt != nil {
		revokedAt = device.RevokedAt
	}
	return deviceRegistrationJSON{DeviceID: device.ID, InstallID: device.InstallID,
		Platform: device.Platform, HasPushToken: device.HasPushToken,
		ActiveAt: device.ActiveAt, RevokedAt: revokedAt}
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	devices, err := s.Store.ListDevices(r.Context(), info.OwnerID)
	if err != nil {
		s.databaseOrInternal(w, r, err)
		return
	}
	items := make([]deviceRegistrationJSON, 0, len(devices))
	for _, device := range devices {
		items = append(items, deviceJSONFrom(device))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type registerDeviceRequest struct {
	InstallID string `json:"installId"`
	Platform  string `json:"platform"`
	PushToken string `json:"pushToken"`
}

func (s *Server) registerDevice(w http.ResponseWriter, r *http.Request) {
	var body registerDeviceRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	info, _ := authFrom(r)
	device, err := s.Store.RegisterDevice(r.Context(), info.OwnerID, body.InstallID,
		body.Platform, body.PushToken, s.Now())
	if err != nil {
		s.writeNotificationError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, deviceJSONFrom(device))
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	if err := s.Store.RevokeDevice(r.Context(), info.OwnerID, r.PathValue("deviceId"),
		s.Now()); err != nil {
		s.writeNotificationError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeNotificationError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrInvalidNotificationSettings), errors.Is(err, store.ErrInvalidDevice):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), correlationOf(r))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Device not found", correlationOf(r))
	case errors.Is(err, store.ErrDeletionInProgress):
		writeError(w, http.StatusConflict, "deletion_in_progress",
			"An account deletion request is in progress", correlationOf(r))
	default:
		s.databaseOrInternal(w, r, err)
	}
}
