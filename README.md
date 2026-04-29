# Shortener

![Shortener](shortener.png)

Локальный сервис сокращения URL-адресов с нативным графическим интерфейсом и встроенным генератором QR-кодов. Разработано на Go с использованием библиотеки Gio (gioui.org)

## Стек

- **Язык:** Go 1.26.1
- **GUI Framework:** Gio (аппаратное ускорение, режим immediate mode)
- **Networking:** Стандартная библиотека net/http
- **Хранилище:** Сохранение в JSON-файл
- **Concurrency:** Безопасный доступ через sync.RWMutex и паттерн wakeup для UI

## Функциональные возможности

- **Local-First:** Все данные хранятся локально в links.json; внешняя БД не требуется
- **Мгновенная обработка:** Валидация URL и генерация QR-кода
- **QR Engine:** Высококонтрастные коды с фильтрацией Nearest Neighbor для точности сканирования
- **Аналитика:** Отслеживание кликов в реальном времени и управление историей
- **Интеграция с ОС:** Поддержка системного буфера обмена и ресурсов Windows

## Установка

1. Клонировать репозиторий:
```bash
git clone https://github.com/qsemyon/shortener-golang
cd shortener-golang
```

2. Установить зависимости:
```bash
go mod tidy
```
3. Компиляция
```bash
go run .
```
## Сборка для Production (Windows)
1. Установить утилиту для работы с ресурсами
```bash
go install github.com/akavel/rsrc@latest
```
2. Сгенерировать объектный файл ресурсов (в корне должен быть url.ico)
```bash
rsrc -arch amd64 -ico url.ico -o main.syso
```
3. Компиляция
```bash
go build -ldflags="-H windowsgui -s -w" -o "Shortener.exe" .
```
## Структура данных
Файл links.json использует следующую схему:
```JSON
{
  "alias": {
    "long_url": "https://google.com",
    "clicks": 4,
    "created_at": "2026-04-21T15:00:00Z"
  }
}
```