// Package state implements the plugin's private data directory persistence:
// configuration, processed event IDs for idempotency and delivery logs.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify-telegram/internal/config"
)

const (
	stateFileName      = "state.json"
	maxProcessedEvents = 2000
	maxDeliveryLogs    = 300
	defaultLogVisible  = 100
	maxLogVisible      = 300
)

// DeliveryLog is one push attempt result kept for the status page.
type DeliveryLog struct {
	ID        int64  `json:"id"`
	Time      string `json:"time"`
	EventID   string `json:"eventId,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Title     string `json:"title,omitempty"`
	Audience  string `json:"audience,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Status    string `json:"status"` // sent | failed | skipped
	Attempts  int    `json:"attempts,omitempty"`
	Error     string `json:"error,omitempty"`
	Test      bool   `json:"test,omitempty"`
	MessageID string `json:"messageId,omitempty"`
}

type diskState struct {
	Version         int           `json:"version"`
	Config          config.Config `json:"config"`
	ProcessedEvents []string      `json:"processedEvents,omitempty"`
	Logs            []DeliveryLog `json:"logs,omitempty"`
	NextLogID       int64         `json:"nextLogId,omitempty"`
	UpdatedAt       string        `json:"updatedAt,omitempty"`
}

// Store serializes access to state.json.
type Store struct {
	mu    sync.Mutex
	dir   string
	path  string
	state diskState
	now   func() time.Time
}

// Open loads or initializes the plugin state in dir.
func Open(dir string) (*Store, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("数据目录为空")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败：%w", err)
	}
	_ = os.Chmod(dir, 0o700)
	s := &Store{
		dir:  dir,
		path: filepath.Join(dir, stateFileName),
		now:  time.Now,
		state: diskState{
			Version:   1,
			Config:    config.Default(),
			NextLogID: 1,
		},
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("读取插件状态失败：%w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s, nil
	}
	var st diskState
	if err := json.Unmarshal(data, &st); err != nil {
		// Corrupt state must not brick the plugin; the host pushes config again.
		return s, nil
	}
	st.Config = st.Config.Normalize()
	if st.Config.TimeoutSeconds < config.MinTimeoutSeconds || st.Config.TimeoutSeconds > config.MaxTimeoutSeconds {
		st.Config.TimeoutSeconds = config.DefaultTimeoutSeconds
	}
	if st.Version == 0 {
		st.Version = 1
	}
	if st.NextLogID <= 0 {
		st.NextLogID = 1
		for _, item := range st.Logs {
			if item.ID >= st.NextLogID {
				st.NextLogID = item.ID + 1
			}
		}
	}
	s.state = st
	return s, nil
}

// Dir returns the plugin data directory.
func (s *Store) Dir() string { return s.dir }

func (s *Store) persistLocked() error {
	s.state.UpdatedAt = s.now().UTC().Format("2006-01-02T15:04:05.000Z")
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(s.path, data, 0o600)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, perm)
	if err := os.Rename(tmpName, path); err != nil {
		// Windows cannot always replace an existing destination.
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			return err
		}
	}
	cleanup = false
	return nil
}

// Config returns a copy of the current config.
func (s *Store) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Config
}

// SaveConfig stores a validated configuration and returns the persisted copy.
func (s *Store) SaveConfig(cfg config.Config) (config.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg = cfg.Normalize()
	cfg.UpdatedAt = s.now().UTC().Format("2006-01-02T15:04:05.000Z")
	s.state.Config = cfg
	if err := s.persistLocked(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// HasProcessedEvent reports whether eventID has already been acknowledged.
func (s *Store) HasProcessedEvent(eventID string) bool {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.state.ProcessedEvents {
		if id == eventID {
			return true
		}
	}
	return false
}

// MarkEventProcessed records eventID and persists state.
func (s *Store) MarkEventProcessed(eventID string) error {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.state.ProcessedEvents {
		if id == eventID {
			return nil
		}
	}
	s.state.ProcessedEvents = append(s.state.ProcessedEvents, eventID)
	if len(s.state.ProcessedEvents) > maxProcessedEvents {
		s.state.ProcessedEvents = s.state.ProcessedEvents[len(s.state.ProcessedEvents)-maxProcessedEvents:]
	}
	return s.persistLocked()
}

// AppendLog stores a delivery log entry (bounded ring) and returns its ID.
func (s *Store) AppendLog(entry DeliveryLog) (DeliveryLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.Time == "" {
		entry.Time = s.now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if s.state.NextLogID <= 0 {
		s.state.NextLogID = 1
	}
	entry.ID = s.state.NextLogID
	s.state.NextLogID++
	s.state.Logs = append(s.state.Logs, entry)
	if len(s.state.Logs) > maxDeliveryLogs {
		s.state.Logs = s.state.Logs[len(s.state.Logs)-maxDeliveryLogs:]
	}
	return entry, s.persistLocked()
}

// Logs returns the most recent delivery logs, newest first.
func (s *Store) Logs(limit int) []DeliveryLog {
	if limit <= 0 {
		limit = defaultLogVisible
	}
	if limit > maxLogVisible {
		limit = maxLogVisible
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DeliveryLog, 0, min(limit, len(s.state.Logs)))
	for i := len(s.state.Logs) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, s.state.Logs[i])
	}
	return out
}
