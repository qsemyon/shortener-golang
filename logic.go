package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"
)

func generateDefaultKey() (string, error) {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (a *App) Shorten(rawURL, customKey string) (string, error) {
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
		key, err = generateDefaultKey()
		if err != nil {
			return "", err
		}
	}

	a.storage.Set(key, Item{
		LongURL:   u,
		CreatedAt: time.Now(),
	})

	return key, nil
}
