package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type MockStorage struct {
	mu   sync.RWMutex
	data map[string]Item
}

func NewMockStorage() *MockStorage {
	return &MockStorage{
		data: make(map[string]Item),
	}
}

func (m *MockStorage) Get(key string) (Item, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	item, ok := m.data[key]
	return item, ok
}

func (m *MockStorage) Set(key string, item Item) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = item
}

func (m *MockStorage) Delete(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
}

func (m *MockStorage) GetAll() map[string]Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	copied := make(map[string]Item, len(m.data))
	for k, v := range m.data {
		copied[k] = v
	}
	return copied
}

func (m *MockStorage) IncrementClicks(key string) (Item, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.data[key]
	if !ok {
		return Item{}, false
	}
	item.Clicks++
	m.data[key] = item
	return item, true
}

func (m *MockStorage) Close() error {
	return nil
}

func TestShorten(t *testing.T) {
	storage := NewMockStorage()
	service := NewLinkService(storage)
	appInstance := NewApp(service)

	tests := []struct {
		name      string
		rawURL    string
		customKey string
		wantErr   bool
		errMsg    string
	}{
		{
			name:      "Valid URL",
			rawURL:    "google.com",
			customKey: "g",
			wantErr:   false,
		},
		{
			name:      "Empty URL",
			rawURL:    "",
			customKey: "",
			wantErr:   true,
			errMsg:    "Введи ссылку",
		},
		{
			name:      "Invalid host",
			rawURL:    "not-a-url",
			customKey: "",
			wantErr:   true,
			errMsg:    "Некорректный URL",
		},
		{
			name:      "URL with protocol",
			rawURL:    "https://github.com",
			customKey: "gh",
			wantErr:   false,
		},
		{
			name:      "Auto-generated key when empty",
			rawURL:    "https://go.dev",
			customKey: "",
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, err := appInstance.service.Shorten(tt.rawURL, tt.customKey)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Shorten() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if err != nil && tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("expected error containing %q, got %q", tt.errMsg, err.Error())
				}
				return
			}

			if tt.customKey != "" && key != tt.customKey {
				t.Errorf("expected custom key %q, got %q", tt.customKey, key)
			}

			if tt.customKey == "" && len(key) != 4 {
				t.Errorf("expected auto-generated 4-character key, got %q", key)
			}

			retrieved, ok := storage.Get(key)
			if !ok {
				t.Fatalf("item not saved in storage for key %q", key)
			}

			expectedPrefix := "https://"
			if strings.HasPrefix(tt.rawURL, "http") {
				expectedPrefix = ""
			}
			expectedURL := expectedPrefix + strings.TrimSpace(tt.rawURL)
			if retrieved.LongURL != expectedURL {
				t.Errorf("saved URL mismatch: expected %q, got %q", expectedURL, retrieved.LongURL)
			}
		})
	}
}

func TestFileStorage(t *testing.T) {
	tmpFile := "test_links.db"
	defer os.Remove(tmpFile)

	s := NewStorage(tmpFile)
	defer s.Close()

	item := Item{LongURL: "https://golang.org", CreatedAt: time.Now()}

	s.Set("go", item)

	retrieved, ok := s.Get("go")
	if !ok || retrieved.LongURL != item.LongURL {
		t.Error("data mismatch or not found")
	}

	incItem, ok := s.IncrementClicks("go")
	if !ok || incItem.Clicks != 1 {
		t.Error("increment failed")
	}

	all := s.GetAll()
	if len(all) != 1 {
		t.Error("GetAll returned wrong count")
	}

	s.Delete("go")
	if _, ok := s.Get("go"); ok {
		t.Error("delete failed")
	}

	s.Set("persist", item)
	s2 := NewStorage(tmpFile)
	defer s2.Close()
	if _, ok := s2.Get("persist"); !ok {
		t.Error("persistence failed")
	}
}

func TestStorageLoadError(t *testing.T) {
	tmpFile := "bad_storage.db"
	os.WriteFile(tmpFile, []byte("{invalid"), 0644)
	defer os.Remove(tmpFile)

	s := NewStorage(tmpFile)
	defer s.Close()
	if len(s.GetAll()) != 0 {
		t.Error("expected empty storage on invalid file")
	}
}

func TestFileStorageConcurrency(t *testing.T) {
	tmpFile := "test_concurrency_links.db"
	defer os.Remove(tmpFile)

	s := NewStorage(tmpFile)
	defer s.Close()
	var wg sync.WaitGroup
	workers := 10
	iterations := 10

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				key := string(rune('a' + id))
				s.Set(key, Item{
					LongURL:   "https://example.com",
					CreatedAt: time.Now(),
				})
				_, _ = s.IncrementClicks(key)
				_ = s.GetAll()
			}
		}(i)
	}
	wg.Wait()

	keys := s.GetAll()
	if len(keys) == 0 {
		t.Error("stored keys should not be empty")
	}
}
func TestServerRedirectAndClicksCount(t *testing.T) {
	storage := NewMockStorage()
	service := NewLinkService(storage)

	item := Item{
		LongURL:   "https://example.com/unique-path",
		Clicks:    0,
		CreatedAt: time.Now(),
	}
	storage.Set("ex", item)

	serverHandler := newRedirectHandler(service)

	t.Run("Redirect Existing Key", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/ex", nil)
		rec := httptest.NewRecorder()

		serverHandler.ServeHTTP(rec, req)

		if rec.Code != http.StatusFound {
			t.Errorf("expected status %d, got %d", http.StatusFound, rec.Code)
		}

		loc := rec.Header().Get("Location")
		if loc != item.LongURL {
			t.Errorf("expected redirect location %q, got %q", item.LongURL, loc)
		}

		savedItem, _ := storage.Get("ex")
		if savedItem.Clicks != 1 {
			t.Errorf("expected click count to be 1, got %d", savedItem.Clicks)
		}
	})

	t.Run("Redirect Non-existent Key", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/notfound", nil)
		rec := httptest.NewRecorder()

		serverHandler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("expected status %d, got %d", http.StatusNotFound, rec.Code)
		}
	})
}
