// Package state persists the monitor's per-service tracking data so that a
// restart does not re-announce statuses that were already reported.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Service holds the mutable tracking data for one watched service.
type Service struct {
	LastState          string `json:"last_state"`
	LastIncident       string `json:"last_incident"`       // created_on of the last DDoS incident announced
	AlertedDays        bool   `json:"alerted_days"`        // days-left threshold alert already sent this episode
	AlertedTraffic     bool   `json:"alerted_traffic"`     // traffic-limit alert already sent
	AlertedLocked      bool   `json:"alerted_locked"`      // locked alert already sent
	AlertedRescue      bool   `json:"alerted_rescue"`      // rescue-active alert already sent
	AlertedPortBlock   bool   `json:"alerted_portblock"`   // ports-blocked alert already sent
	AlertedMaintenance bool   `json:"alerted_maintenance"` // planned-maintenance alert already sent
}

// Store is a concurrency-safe, file-backed map keyed by service ID.
type Store struct {
	path string
	mu   sync.Mutex
	data map[string]*Service
}

// Load reads the store from path. A missing file yields an empty store.
func Load(path string) (*Store, error) {
	s := &Store{path: path, data: map[string]*Service{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if len(b) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		return nil, err
	}
	if s.data == nil {
		s.data = map[string]*Service{}
	}
	return s, nil
}

// Get returns the tracking entry for a service, creating it on first use.
func (s *Store) Get(serviceID string) *Service {
	s.mu.Lock()
	defer s.mu.Unlock()
	svc := s.data[serviceID]
	if svc == nil {
		svc = &Service{}
		s.data[serviceID] = svc
	}
	return svc
}

// Save writes the store atomically (temp file + rename).
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".monitor-state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, s.path)
}
