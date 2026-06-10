package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"
)

type Item struct {
	Key       string
	LongURL   string
	Clicks    int
	CreatedAt time.Time
}

type LinkService struct {
	storage  Repository
	onUpdate func()
}

func NewLinkService(repo Repository) *LinkService {
	return &LinkService{storage: repo}
}

func (s *LinkService) OnUpdate(fn func()) {
	s.onUpdate = fn
}

func generateDefaultKey() (string, error) {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *LinkService) Shorten(rawURL, customKey string) (string, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", errors.New("Введи ссылку")
	}

	if !strings.HasPrefix(u, "http") {
		u = "https://" + u
	}

	parsed, err := url.ParseRequestURI(u)
	if err != nil || !strings.Contains(parsed.Host, ".") {
		return "", errors.New("Некорректный URL")
	}

	key := strings.TrimSpace(customKey)
	if key == "" {
		var err error
		for {
			key, err = generateDefaultKey()
			if err != nil {
				return "", err
			}
			if _, exists := s.storage.Get(key); !exists {
				break
			}
		}
	} else {
		if _, exists := s.storage.Get(key); exists {
			return "", errors.New("Ключ уже занят")
		}
	}

	s.storage.Set(key, Item{
		LongURL:   u,
		CreatedAt: time.Now(),
	})

	return key, nil
}

func (s *LinkService) GetAll() map[string]Item {
	return s.storage.GetAll()
}

func (s *LinkService) Delete(key string) {
	s.storage.Delete(key)
}

func (s *LinkService) GetAndRecordClick(key string) (Item, error) {
	item, ok := s.storage.IncrementClicks(key)
	if !ok {
		return Item{}, errors.New("not found")
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return item, nil
}

func (s *LinkService) Get(key string) (Item, error) {
	item, ok := s.storage.Get(key)
	if !ok {
		return Item{}, errors.New("not found")
	}
	return item, nil
}
