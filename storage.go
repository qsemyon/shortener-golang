package main

import (
	"database/sql"
	"time"

	_ "github.com/glebarez/go-sqlite"
)

type Repository interface {
	Get(key string) (Item, bool)
	Set(key string, item Item)
	Delete(key string)
	GetAll() map[string]Item
	IncrementClicks(key string) (Item, bool)
	Close() error
}

type SQLiteStorage struct {
	db *sql.DB
}

func NewStorage(path string) Repository {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		panic(err)
	}

	db.SetMaxOpenConns(1)

	query := `
	CREATE TABLE IF NOT EXISTS links (
		key TEXT PRIMARY KEY,
		long_url TEXT,
		clicks INTEGER,
		created_at TEXT
	);`
	_, _ = db.Exec(query)

	return &SQLiteStorage{db: db}
}

func (s *SQLiteStorage) Get(key string) (Item, bool) {
	var item Item
	var createdAt string
	err := s.db.QueryRow("SELECT long_url, clicks, created_at FROM links WHERE key = ?", key).Scan(&item.LongURL, &item.Clicks, &createdAt)
	if err != nil {
		return Item{}, false
	}
	item.Key = key
	item.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	return item, true
}

func (s *SQLiteStorage) Set(key string, item Item) {
	_, _ = s.db.Exec("INSERT OR REPLACE INTO links (key, long_url, clicks, created_at) VALUES (?, ?, ?, ?)",
		key, item.LongURL, item.Clicks, item.CreatedAt.Format(time.RFC3339))
}

func (s *SQLiteStorage) Delete(key string) {
	_, _ = s.db.Exec("DELETE FROM links WHERE key = ?", key)
}

func (s *SQLiteStorage) GetAll() map[string]Item {
	rows, err := s.db.Query("SELECT key, long_url, clicks, created_at FROM links")
	if err != nil {
		return make(map[string]Item)
	}
	defer rows.Close()

	items := make(map[string]Item)
	for rows.Next() {
		var key, createdAt string
		var item Item
		if err := rows.Scan(&key, &item.LongURL, &item.Clicks, &createdAt); err == nil {
			item.Key = key
			item.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
			items[key] = item
		}
	}
	return items
}

func (s *SQLiteStorage) IncrementClicks(key string) (Item, bool) {
	_, err := s.db.Exec("UPDATE links SET clicks = clicks + 1 WHERE key = ?", key)
	if err != nil {
		return Item{}, false
	}
	return s.Get(key)
}

func (s *SQLiteStorage) Close() error {
	return s.db.Close()
}
