package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrExists is returned on unique-name collisions.
var ErrExists = errors.New("already_exists")

// FamilySettings is the family content filter block.
type FamilySettings struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
}

// PortalSettings is the sign-in page branding block.
type PortalSettings struct {
	Title           string `json:"title"`
	ReminderEnabled bool   `json:"reminder_enabled"`
	ReminderText    string `json:"reminder_text"`
	AudioURL        string `json:"audio_url"`
	AudioAutoplay   bool   `json:"audio_autoplay"`
	Theme           string `json:"theme"`
	SupportWhatsApp string `json:"support_whatsapp,omitempty"`
	SupportEmail    string `json:"support_email,omitempty"`
}

// EntitySettings is entity.settings_json.
type EntitySettings struct {
	Family FamilySettings `json:"family"`
	Portal PortalSettings `json:"portal"`
}

// DefaultSettings matches the shipped defaults (cleanbrowsing on, English title).
func DefaultSettings() EntitySettings {
	return EntitySettings{
		Family: FamilySettings{Enabled: true, Provider: "cleanbrowsing"},
		Portal: PortalSettings{
			Title:           "SuperWiFi",
			ReminderEnabled: true,
			ReminderText:    "Does he not know that Allah sees? [96:14]",
			Theme:           "modern-indigo",
		},
	}
}

// Entity is the hotspot business row.
type Entity struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	TimeZone          string         `json:"time_zone"`
	Currency          string         `json:"currency"`
	PortalRevisitHour int            `json:"portal_revisit_hours"`
	Settings          EntitySettings `json:"-"`
	Rev               int            `json:"rev"`
}

// Location returns the entity time zone as a Location.
func (e *Entity) Location() *time.Location {
	loc, err := time.LoadLocation(e.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// GetEntity loads the single entity row (ErrNotFound before `sw init`).
func (s *Store) GetEntity() (*Entity, error) {
	row := s.Core.QueryRow(`select id, name, time_zone, currency, portal_revisit_hours, settings_json, rev from entity limit 1`)
	var e Entity
	var raw string
	if err := row.Scan(&e.ID, &e.Name, &e.TimeZone, &e.Currency, &e.PortalRevisitHour, &raw, &e.Rev); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	e.Settings = DefaultSettings()
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &e.Settings)
	}
	if e.Settings.Portal.Title == "" {
		e.Settings.Portal.Title = DefaultSettings().Portal.Title
	}
	return &e, nil
}

// InitEntity creates the offline entity (one row).
func (s *Store) InitEntity(name, tz, currency string) (*Entity, error) {
	if _, err := s.GetEntity(); err == nil {
		return nil, ErrExists
	}
	if tz == "" {
		tz = "Asia/Dhaka"
	}
	if currency == "" {
		currency = "BDT"
	}
	def := DefaultSettings()
	raw, _ := json.Marshal(def)
	id := uuid()
	_, err := s.Core.Exec(`insert into entity(id, name, time_zone, currency, portal_revisit_hours, settings_json, rev)
		values (?, ?, ?, ?, 24, ?, 0)`, id, name, tz, currency, string(raw))
	if err != nil {
		return nil, err
	}
	return s.GetEntity()
}

// SaveSettings persists settings_json (family + portal branding).
func (s *Store) SaveSettings(set EntitySettings) error {
	raw, _ := json.Marshal(set)
	_, err := s.Core.Exec(`update entity set settings_json = ?`, string(raw))
	return err
}

// Secret returns a node-local binary secret, creating it on first use.
func (s *Store) Secret(name string, length int) ([]byte, error) {
	for {
		var val []byte
		err := s.Core.QueryRow(`select value from local_secret where name = ?`, name).Scan(&val)
		if err == nil {
			return val, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		buf := make([]byte, length)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		if _, err := s.Core.Exec(`insert or replace into local_secret(name, value) values (?, ?)`, name, buf); err != nil {
			return nil, err
		}
	}
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[v>>4], hex[v&0xf])
	}
	return string(out)
}

// UUID exposes the generator to other packages.
func UUID() string { return uuid() }

// ErrDeviceNotBound: slot has no device bound (cannot be promoted).
var ErrDeviceNotBound = errors.New("device_not_bound")

// ErrManageInDashboard: the portal routes this removal to the dashboard.
var ErrManageInDashboard = errors.New("manage_in_dashboard")
