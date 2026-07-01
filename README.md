# Bank Service — REST API банковского сервиса

Банковский REST API на Go с регистрацией пользователей, управлением счетами, виртуальными картами, кредитами, аналитикой и интеграциями с ЦБ РФ (SOAP) и SMTP.

**Стек:** Go 1.23+, PostgreSQL 17, gorilla/mux, JWT, logrus, bcrypt, PGP, HMAC-SHA256.

## Быстрый старт

### Требования

- Go 1.23+
- Docker и Docker Compose
- Git (для публикации на GitHub)

### Установка зависимостей

```bash
go mod download
```

Внешние библиотеки подтягиваются автоматически из `go.mod`:

| Библиотека | Назначение |
|------------|------------|
| `github.com/gorilla/mux` | HTTP-маршрутизация |
| `github.com/lib/pq` | Драйвер PostgreSQL |
| `github.com/golang-jwt/jwt/v5` | JWT-аутентификация |
| `github.com/sirupsen/logrus` | Логирование |
| `golang.org/x/crypto` | bcrypt, PGP (openpgp) |
| `github.com/go-mail/mail/v2` | SMTP-уведомления |
| `github.com/beevik/etree` | Парсинг XML (ЦБ РФ) |
| `github.com/joho/godotenv` | Загрузка `.env` |

### Настройка окружения

Переменные окружения заданы в файле `.env` в корне проекта (для учебного проекта он включён в репозиторий). При необходимости отредактируйте значения `JWT_SECRET`, `PGP_PASSPHRASE`, `HMAC_SECRET`. Для SMTP укажите реальные учётные данные или оставьте `SMTP_PASS` пустым — письма будут пропускаться с предупреждением в логах.

### Запуск PostgreSQL

```bash
docker compose up -d
```

Миграции применяются автоматически из `migrations/001_init.sql` при первом старте контейнера.

### Запуск сервера

```bash
go run ./cmd/server
```

Или сборка бинарника:

```bash
go build -o bin/server ./cmd/server
./bin/server        # Linux/macOS
bin\server.exe      # Windows
```

Сервер слушает порт из `SERVER_PORT` (по умолчанию `8080`).

## API

Все защищённые эндпоинты требуют заголовок:

```
Authorization: Bearer <JWT-токен>
```

Токен выдаётся при регистрации или входе, срок действия — **24 часа**.

### Публичные эндпоинты

| Метод | Путь | Описание |
|-------|------|----------|
| POST | `/register` | Регистрация (`username`, `email`, `password`) |
| POST | `/login` | Вход (`email`, `password`) → JWT |

### Защищённые эндпоинты

| Метод | Путь | Описание |
|-------|------|----------|
| POST | `/accounts` | Создать счёт (RUB) |
| GET | `/accounts` | Список счетов пользователя |
| GET | `/accounts/{accountId}` | Получить счёт |
| POST | `/accounts/{accountId}/deposit` | Пополнение (`amount`) |
| POST | `/accounts/{accountId}/withdraw` | Списание (`amount`) |
| POST | `/transfer` | Перевод (`from_account_id`, `to_account_id`, `amount`) |
| POST | `/cards` | Выпуск карты (`account_id`) — CVV возвращается **один раз** |
| GET | `/cards` | Список карт (маскированный номер) |
| GET | `/cards/{cardId}` | Просмотр карты (полный номер) |
| POST | `/cards/{cardId}/pay` | Оплата (`amount`, `cvv`) |
| POST | `/credits` | Оформление кредита (`account_id`, `principal`, `term_months`) |
| GET | `/credits` | Список кредитов |
| GET | `/credits/{creditId}/schedule` | График платежей |
| GET | `/analytics` | Аналитика доходов/расходов и кредитной нагрузки |
| GET | `/accounts/{accountId}/predict?days=30` | Прогноз баланса (1–365 дней) |
| GET | `/key-rate` | Ключевая ставка ЦБ РФ + маржа банка |

### Пример сценария

```bash
# 1. Регистрация
curl -s -X POST http://localhost:8080/register \
  -H "Content-Type: application/json" \
  -d '{"username":"ivan","email":"ivan@mail.ru","password":"password123"}'

# 2. Создание счёта (подставьте token из ответа)
curl -s -X POST http://localhost:8080/accounts \
  -H "Authorization: Bearer <token>"

# 3. Пополнение
curl -s -X POST http://localhost:8080/accounts/1/deposit \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -d '{"amount": 10000}'
```

## Тестирование

### Smoke-тест (интеграционный)

Убедитесь, что PostgreSQL и сервер запущены, затем:

```powershell
# Windows
powershell -ExecutionPolicy Bypass -File scripts/smoke_test.ps1
```

Скрипт проверяет 20 сценариев: регистрацию, счета, карты (включая оплату), переводы, кредиты, аналитику, прогноз, ключевую ставку и отказ без JWT.

### Ручная проверка

1. `docker compose up -d`
2. `go run ./cmd/server`
3. Выполните запросы из раздела «Пример сценария» или запустите smoke-тест.

## Структура проекта

```
bank-service/
├── cmd/server/           # Точка входа приложения
├── internal/
│   ├── config/           # Конфигурация из переменных окружения
│   ├── crypto/           # bcrypt, PGP, HMAC, алгоритм Луна
│   ├── database/         # Подключение к PostgreSQL
│   ├── models/           # Модели данных и валидация
│   ├── repository/       # SQL-репозитории
│   ├── service/          # Бизнес-логика
│   ├── handler/          # HTTP-обработчики
│   ├── middleware/       # JWT и логирование запросов
│   ├── router/           # Маршрутизация
│   ├── scheduler/        # Шедулер кредитных платежей
│   └── integration/      # ЦБ РФ (SOAP), SMTP
├── migrations/           # SQL-миграции
├── scripts/              # Smoke-тест
├── docker-compose.yml
├── .env
└── go.mod
```

## Документация по модулям

### `internal/models`

Структуры данных, соответствующие таблицам БД и DTO для API. JSON-теги для сериализации. Методы `Validate()` проверяют email, username, пароль, суммы, CVV, параметры кредита и переводов. Уникальность `email`/`username` обеспечивается на уровне БД и репозитория.

### `internal/repository`

Инкапсуляция SQL-запросов с параметризацией (`$1`, `$2`, …). Обработка ошибок: `ErrNotFound`, `ErrDuplicate`, `ErrInsufficient`. Транзакции (`BeginTx`, `*Tx` методы) для переводов, кредитов и платежей.

### `internal/service`

Бизнес-логика:

- **Auth** — регистрация, вход, JWT (24 ч)
- **Account** — счета, пополнение, списание, переводы (с проверкой владельца)
- **Card** — генерация карт (Луна), PGP-шифрование, HMAC, оплата
- **Credit** — аннуитетные платежи, график, штрафы +10%, интеграция с ЦБ
- **Analytics** — доходы/расходы, кредитная нагрузка, прогноз баланса

Логирование ключевых операций через logrus.

### `internal/handler`

Парсинг JSON, валидация входных данных, вызов сервисов, формирование JSON-ответов и HTTP-статусов.

### `internal/middleware`

- `AuthMiddleware` — проверка JWT, блокировка неавторизованных запросов, `userID` в контексте
- `LoggingMiddleware` — логирование каждого HTTP-запроса

### `internal/integration/cbr`

SOAP-запрос к `https://www.cbr.ru/DailyInfoWebServ/DailyInfo.asmx` (метод `KeyRate`), парсинг XML через etree, добавление маржи банка.

### `internal/integration/smtp`

Отправка HTML-уведомлений о платежах и просрочках через gomail (TLS, порт 587).

### `internal/scheduler`

Фоновая обработка просроченных кредитных платежей каждые `SCHEDULER_INTERVAL_HOURS` часов (по умолчанию 12).

### `internal/crypto`

- Пароли и CVV — bcrypt
- Номер и срок карты — симметричное PGP-шифрование
- Целостность данных карты — HMAC-SHA256
- Генерация номера карты с проверкой алгоритма Луна

## Безопасность

| Данные | Метод защиты |
|--------|--------------|
| Пароли | bcrypt |
| CVV | bcrypt-хеш |
| Номер и срок карты | PGP + HMAC |
| API | JWT (`JWT_SECRET`) |
| Счета | Проверка `user_id` владельца |

## База данных

Таблицы: `users`, `accounts`, `cards`, `transactions`, `credits`, `payment_schedules`. Расширение `pgcrypto` включено. Валюта — только RUB.

## Переменные окружения

| Переменная | Описание | По умолчанию |
|------------|----------|--------------|
| `DATABASE_URL` | Строка подключения PostgreSQL | `postgres://bank:bankpass@localhost:5432/bankdb?sslmode=disable` |
| `JWT_SECRET` | Секрет для JWT | — |
| `PGP_PASSPHRASE` | Ключ PGP-шифрования карт | — |
| `HMAC_SECRET` | Секрет HMAC | — |
| `SERVER_PORT` | Порт HTTP-сервера | `8080` |
| `LOG_LEVEL` | Уровень logrus (`debug`, `info`, …) | `info` |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS` | Настройки SMTP | — |
| `SCHEDULER_INTERVAL_HOURS` | Интервал шедулера | `12` |
| `BANK_MARGIN_PERCENT` | Маржа к ставке ЦБ | `5` |

## Публикация на GitHub

```bash
git init
git add .
git commit -m "Initial commit: bank REST API"
git remote add origin <url-репозитория>
git push -u origin main
```

Файл `.env` включён в репозиторий для удобства проверки учебного проекта.
