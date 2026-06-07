package main

import (
	"encoding/json"
	"os"
	"sync"
)

type Repository interface {
	Get(key string) (Item, bool)
	Set(key string, item Item)
	Delete(key string)
	GetAll() map[string]Item
	IncrementClicks(key string) (Item, bool)
}

type FileStorage struct {
	mu   sync.RWMutex
	urls map[string]Item
	path string
}

func NewStorage(path string) *FileStorage {
	s := &FileStorage{
		urls: make(map[string]Item),
		path: path,
	}
	s.load()
	return s
}

func (s *FileStorage) load() {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(f, &s.urls)
}

func (s *FileStorage) save() {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	js, err := json.MarshalIndent(s.urls, "", " ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, js, 0644)
}

func (s *FileStorage) Get(key string) (Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.urls[key]
	return item, ok
}

func (s *FileStorage) Set(key string, item Item) {
	s.mu.Lock()
	s.urls[key] = item
	s.mu.Unlock()
	s.save()
}

func (s *FileStorage) Delete(key string) {
	s.mu.Lock()
	delete(s.urls, key)
	s.mu.Unlock()
	s.save()
}

func (s *FileStorage) GetAll() map[string]Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copied := make(map[string]Item, len(s.urls))
	for k, v := range s.urls {
		copied[k] = v
	}
	return copied
}

func (s *FileStorage) IncrementClicks(key string) (Item, bool) {
	s.mu.Lock()
	item, ok := s.urls[key]
	if ok {
		item.Clicks++
		s.urls[key] = item
	}
	s.mu.Unlock()
	if ok {
		s.save()
	}
	return item, ok
}
